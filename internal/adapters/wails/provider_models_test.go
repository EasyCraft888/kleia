package wails_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type fakeLister struct {
	asked  []ports.ProviderConfig
	models []string
	err    error
	// started, when set, is told a listing started; the listing then waits
	// for release.
	started chan struct{}
	release chan struct{}
}

func (fake *fakeLister) ListModels(_ context.Context, provider ports.ProviderConfig) ([]string, error) {
	fake.asked = append(fake.asked, provider)
	if fake.started != nil {
		fake.started <- struct{}{}
		<-fake.release
	}
	return fake.models, fake.err
}

// lastTest is the last test the settings show for a provider.
func lastTest(t *testing.T, service *wails.SettingsService, id string) *wails.ProviderTestView {
	t.Helper()
	for _, view := range service.Get(context.Background()).Providers {
		if view.ID == id {
			return view.LastTest
		}
	}
	t.Fatalf("no provider %q", id)
	return nil
}

// failure is the code and provider of a failed test.
func failure(test wails.ProviderTestView) string {
	if test.Error == nil {
		return ""
	}
	return fmt.Sprintf("%s %s", test.Error.Code, test.Error.Params["provider"])
}

func TestTestProvider(t *testing.T) {
	service, _, _, _ := newSettings(t)
	ctx := context.Background()
	before := time.Now().Truncate(time.Second)
	got, err := service.TestProvider(ctx, "ollama")
	if err != nil || got.OK || failure(got) != "model.unreachable ollama" {
		t.Errorf("without a lister: %+v, %v", got, err)
	}
	lister := &fakeLister{models: []string{"qwen2.5:7b"}}
	wails.WithModelLister(service, lister)
	// A provider not enabled yet is asked at its known address.
	got, err = service.TestProvider(ctx, "ollama")
	if err != nil || !got.OK || got.Error != nil || !slices.Equal(got.Models, []string{"qwen2.5:7b"}) || lister.asked[0].BaseURL != "http://localhost:11434/v1" {
		t.Errorf("ollama: %+v, %v, %+v", got, err, lister.asked)
	}
	if testedAt, err := time.Parse(time.RFC3339, got.TestedAt); err != nil || testedAt.Before(before) {
		t.Errorf("tested at %q: %v", got.TestedAt, err)
	}
	if last := lastTest(t, service, "ollama"); last == nil || !last.OK {
		t.Errorf("last test %+v", last)
	}
	if last := lastTest(t, service, "lmstudio"); last != nil {
		t.Errorf("lmstudio was not tested: %+v", last)
	}
	if _, err := service.TestProvider(ctx, "mystery"); code(err) != errcode.SettingsUnknownProvider {
		t.Errorf("unknown provider: %v", err)
	}
	// A failed listing is a result, never an error.
	lister.err = &ports.ModelError{Provider: "openrouter", Err: fmt.Errorf("%w: 401", ports.ErrModelUnauthorized)}
	got, err = service.TestProvider(ctx, "openrouter")
	if err != nil || got.OK || failure(got) != "model.unauthorized openrouter" || len(got.Models) != 0 {
		t.Errorf("refused: %+v, %v", got, err)
	}
	// A cancellation is returned, not recorded.
	lister.err = fmt.Errorf("catalog: %w", context.Canceled)
	if _, err := service.TestProvider(ctx, "lmstudio"); code(err) != errcode.Cancelled {
		t.Errorf("cancelled: %v", err)
	}
	if last := lastTest(t, service, "lmstudio"); last != nil {
		t.Errorf("a cancelled test was recorded: %+v", last)
	}
}

// A ticked model the server lacks fails the test with model.not_found,
// derived when read: unticking it passes with no new request.
func TestNotFoundIsDerived(t *testing.T) {
	service, _, _, _ := newSettings(t)
	ctx := context.Background()
	lister := &fakeLister{models: []string{"qwen2.5:7b"}}
	wails.WithModelLister(service, lister)
	if err := service.SaveProviderModels("ollama", []string{"qwen2.5:7b", "llama9"}); err != nil {
		t.Fatal(err)
	}
	got, err := service.TestProvider(ctx, "ollama")
	if err != nil || got.OK || failure(got) != "model.not_found ollama" || !slices.Equal(got.Models, []string{"qwen2.5:7b"}) {
		t.Errorf("not found: %+v, %v", got, err)
	}
	if err := service.SaveProviderModels("ollama", []string{"qwen2.5:7b"}); err != nil {
		t.Fatal(err)
	}
	if last := lastTest(t, service, "ollama"); last == nil || !last.OK || len(lister.asked) != 1 {
		t.Errorf("after unticking: %+v, %d requests", last, len(lister.asked))
	}
}

// A test still running when the provider's address changes does not record
// a result of the former address.
func TestAnOlderTestIsDiscarded(t *testing.T) {
	service, _, _, _ := newSettings(t)
	lister := &fakeLister{models: []string{"qwen2.5:7b"}, started: make(chan struct{}), release: make(chan struct{})}
	wails.WithModelLister(service, lister)
	done := make(chan wails.ProviderTestView)
	go func() {
		test, _ := service.TestProvider(context.Background(), "ollama")
		done <- test
	}()
	<-lister.started
	if err := service.SaveProviderURL("ollama", "http://192.168.1.8:11434/v1"); err != nil {
		t.Fatal(err)
	}
	close(lister.release)
	if test := <-done; !test.OK {
		t.Errorf("the test itself: %+v", test)
	}
	if last := lastTest(t, service, "ollama"); last != nil {
		t.Errorf("the test of the former address was recorded: %+v", last)
	}
}

// pausingStore holds its next read once paused: the reader has its
// settings, and waits for release before going on.
type pausingStore struct {
	*yamlconfig.Store
	paused  chan struct{}
	release chan struct{}
}

func (store *pausingStore) Current() ports.Settings {
	settings := store.Store.Current()
	if store.paused != nil {
		paused := store.paused
		store.paused = nil
		close(paused)
		<-store.release
	}
	return settings
}

// An address saved after a test read the former one, but before its listing
// started, does not get the result of the former address.
func TestATestOfTheFormerAddressIsDiscarded(t *testing.T) {
	_, yaml, secrets, _ := newSettings(t)
	store := &pausingStore{Store: yaml, paused: make(chan struct{}), release: make(chan struct{})}
	service := wails.NewSettingsService(store, secrets, nil, nil)
	wails.WithModelLister(service, &fakeLister{models: []string{"qwen2.5:7b"}})
	paused := store.paused
	done := make(chan wails.ProviderTestView)
	go func() {
		test, _ := service.TestProvider(context.Background(), "ollama")
		done <- test
	}()
	<-paused
	if err := service.SaveProviderURL("ollama", "http://192.168.1.8:11434/v1"); err != nil {
		t.Fatal(err)
	}
	close(store.release)
	if test := <-done; !test.OK {
		t.Errorf("the test itself: %+v", test)
	}
	if last := lastTest(t, service, "ollama"); last != nil {
		t.Errorf("the test of the former address was recorded under the new one: %+v", last)
	}
}

func TestSaveProviderKeyTestsIt(t *testing.T) {
	service, _, secrets, _ := newSettings(t)
	ctx := context.Background()
	lister := &fakeLister{err: &ports.ModelError{Provider: "openai", Err: ports.ErrModelUnauthorized}}
	wails.WithModelLister(service, lister)
	got, err := service.SaveProviderKey(ctx, "openai", "sk-proj-abcdefghij7f3a")
	if err != nil || got.OK || failure(got) != "model.unauthorized openai" {
		t.Errorf("refused key: %+v, %v", got, err)
	}
	if secrets["provider/openai"] != "sk-proj-abcdefghij7f3a" {
		t.Errorf("the refused key was not saved: %v", secrets)
	}
	if last := lastTest(t, service, "openai"); last == nil || last.OK {
		t.Errorf("last test %+v", last)
	}
}

type failingSecrets struct{ memorySecrets }

func (failingSecrets) Delete(context.Context, ports.SecretRef) error {
	return errors.New("keychain locked")
}

func TestRemoveProviderKey(t *testing.T) {
	service, store, secrets, _ := newSettings(t)
	ctx := context.Background()
	wails.WithModelLister(service, &fakeLister{models: []string{"gpt-5.1"}})
	if _, err := service.SaveProviderKey(ctx, "openai", "sk-proj-abcdefghij7f3a"); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveProviderModels("openai", []string{"gpt-5.1"}); err != nil {
		t.Fatal(err)
	}
	if err := service.RemoveProviderKey(ctx, "openai"); err != nil {
		t.Fatal(err)
	}
	if _, ok := secrets["provider/openai"]; ok {
		t.Error("the key is still in the keychain")
	}
	if provider := store.Current().Providers; len(provider) != 1 || provider[0].APIKey != "provider/openai" || !slices.Equal(provider[0].Models, []string{"gpt-5.1"}) {
		t.Errorf("config %+v", provider)
	}
	if last := lastTest(t, service, "openai"); last != nil {
		t.Errorf("last test kept: %+v", last)
	}
	// Idempotent; a provider without a key has none to remove.
	if err := service.RemoveProviderKey(ctx, "openai"); err != nil {
		t.Errorf("removed again: %v", err)
	}
	if err := service.RemoveProviderKey(ctx, "ollama"); err != nil {
		t.Errorf("no key: %v", err)
	}
	if err := service.RemoveProviderKey(ctx, "mystery"); code(err) != errcode.SettingsUnknownProvider {
		t.Errorf("unknown provider: %v", err)
	}
}

func TestRemoveProviderKeyWithoutKeychain(t *testing.T) {
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := wails.NewSettingsService(store, nil, nil, nil).RemoveProviderKey(ctx, "openai"); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain: %v", err)
	}
	locked := wails.NewSettingsService(store, failingSecrets{memorySecrets{}}, nil, nil)
	if err := locked.RemoveProviderKey(ctx, "openai"); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("locked keychain: %v", err)
	}
}

// The first models picked become the default; a default that still
// resolves is kept.
func TestPickedModelsBecomeTheDefault(t *testing.T) {
	service, store, _, _ := newSettings(t)
	ctx := context.Background()
	if _, err := service.SaveProviderKey(ctx, "anthropic", "sk-ant-api03-abcdefgh7f3a"); err != nil {
		t.Fatal(err)
	}
	if got := service.Get(ctx).DefaultModel; got != "anthropic/claude-opus-5-5" {
		t.Errorf("effective default with a key only: %q", got)
	}
	if err := service.SaveProviderModels("ollama", []string{"qwen2.5:7b"}); err != nil {
		t.Fatal(err)
	}
	if got := store.Current().DefaultModel; got != "ollama/qwen2.5:7b" {
		t.Errorf("default after picking = %q", got)
	}
	if err := service.SaveProviderModels("lmstudio", []string{"qwen3-32b"}); err != nil {
		t.Fatal(err)
	}
	if got := service.Get(ctx).DefaultModel; got != "ollama/qwen2.5:7b" {
		t.Errorf("default changed by another provider: %q", got)
	}
	if err := service.SaveProviderModels("ollama", nil); err != nil {
		t.Fatal(err)
	}
	if got := service.Get(ctx).DefaultModel; got != "lmstudio/qwen3-32b" {
		t.Errorf("default after unticking = %q", got)
	}
}
