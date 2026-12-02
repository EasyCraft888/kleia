package wails_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The toolkit's API key in its section (E45-2): saved with the address, in
// the keychain, bound to the address; deleted by a new address.

// The keychain references of the toolkit keys of the tests' hosts.
var (
	oldRef       = ports.ToolkitKeyRef("https://old.example.com")
	otherRef     = ports.ToolkitKeyRef("https://other.example.com")
	lanReference = ports.ToolkitKeyRef("http://192.168.1.10:8765")
)

// toolkitVault is a keychain whose writes can fail.
type toolkitVault struct {
	memorySecrets
	setErr, deleteErr error
	deletes           int
}

func (vault *toolkitVault) Set(ctx context.Context, reference ports.SecretRef, value string) error {
	if vault.setErr != nil {
		return vault.setErr
	}
	return vault.memorySecrets.Set(ctx, reference, value)
}

func (vault *toolkitVault) Delete(ctx context.Context, reference ports.SecretRef) error {
	vault.deletes++
	if vault.deleteErr != nil {
		return vault.deleteErr
	}
	return vault.memorySecrets.Delete(ctx, reference)
}

func newKeyedToolkit(t *testing.T, change func(*ports.Settings)) (*wails.ToolkitService, *yamlconfig.Store, *toolkitVault) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if change != nil {
		change(&settings)
	}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	vault := &toolkitVault{memorySecrets: memorySecrets{}}
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	return wails.NewToolkitService(wails.ToolkitDeps{Store: store, Now: func() time.Time { return now }, Secrets: vault}), store, vault
}

// keyFor saves a key for url in the settings (and the vault, by the caller).
func keyFor(url string) func(*ports.Settings) {
	return func(settings *ports.Settings) {
		usingTheToolkit(settings)
		settings.Toolkit = ports.ToolkitSettings{URL: url, APIKey: ports.ToolkitKeyRef(url), APIKeyFor: url}
	}
}

func TestToolkitKeyTypedAloneKeepsTheConsents(t *testing.T) {
	service, store, vault := newKeyedToolkit(t, usingTheToolkit)
	if service.View().HasKey {
		t.Fatal("a key before any was saved")
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", APIKey: "  secret  "}); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if settings.Toolkit.APIKey != oldRef || settings.Toolkit.APIKeyFor != "https://old.example.com" || vault.memorySecrets[oldRef] != "secret" {
		t.Fatalf("saved %+v, vault %v", settings.Toolkit, vault.memorySecrets)
	}
	if settings.Transcription.ConsentedAt.IsZero() || settings.Knowledge.Embedder.ConsentedAt.IsZero() {
		t.Error("a key change withdrew the consents")
	}
	if !service.View().HasKey {
		t.Error("the section shows no key")
	}
}

func TestToolkitKeyAndClearAtOnceIsRefused(t *testing.T) {
	service, _, vault := newKeyedToolkit(t, nil)
	err := service.Set(wails.ToolkitChoiceView{APIKey: "k", ClearKey: true})
	if code(err) != errcode.SettingsInvalid || len(vault.memorySecrets) != 0 {
		t.Errorf("%v, vault %v", err, vault.memorySecrets)
	}
}

func TestToolkitClearKey(t *testing.T) {
	service, store, vault := newKeyedToolkit(t, keyFor("https://old.example.com"))
	vault.memorySecrets[oldRef] = "secret"
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil {
		t.Fatal(err)
	}
	if toolkit := store.Current().Toolkit; toolkit.APIKey != "" || toolkit.APIKeyFor != "" || len(vault.memorySecrets) != 0 || service.View().HasKey {
		t.Errorf("saved %+v, vault %v", toolkit, vault.memorySecrets)
	}
	// Clearing a key already gone from the keychain is fine.
	service, store, vault = newKeyedToolkit(t, keyFor("https://old.example.com"))
	vault.deleteErr = fmt.Errorf("keychain: %w", ports.ErrSecretNotFound)
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil || store.Current().Toolkit.APIKey != "" {
		t.Errorf("%v, %+v", err, store.Current().Toolkit)
	}
}

func TestToolkitNewAddressDeletesTheKey(t *testing.T) {
	service, store, vault := newKeyedToolkit(t, keyFor("https://old.example.com"))
	vault.memorySecrets[oldRef] = "secret"
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	settings := store.Current()
	if settings.Toolkit.APIKey != "" || settings.Toolkit.APIKeyFor != "" || len(vault.memorySecrets) != 0 {
		t.Errorf("saved %+v, vault %v", settings.Toolkit, vault.memorySecrets)
	}
	if !settings.Transcription.ConsentedAt.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("consents not renewed: %+v", settings.Transcription)
	}
	// A key typed with the new address is bound to it.
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://other.example.com/", Consent: true, APIKey: "k2"}); err != nil {
		t.Fatal(err)
	}
	if toolkit := store.Current().Toolkit; toolkit.APIKey != otherRef || toolkit.APIKeyFor != "https://other.example.com" || vault.memorySecrets[otherRef] != "k2" {
		t.Errorf("saved %+v, vault %v", toolkit, vault.memorySecrets)
	}
	// The same endpoint written differently keeps it.
	if err := service.Set(wails.ToolkitChoiceView{URL: "HTTPS://OTHER.example.com", Consent: true}); err != nil || !service.View().HasKey {
		t.Errorf("%v, view %+v", err, service.View())
	}
}

func TestToolkitKeyOverPlainHTTPOffLoopbackIsRefused(t *testing.T) {
	service, store, vault := newKeyedToolkit(t, nil)
	err := service.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Trusted: true, APIKey: "k"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInsecureTransport || coded.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("typed: %v", err)
	}
	if len(vault.memorySecrets) != 0 || store.Current().Toolkit != (ports.ToolkitSettings{}) {
		t.Errorf("saved %+v, vault %v", store.Current().Toolkit, vault.memorySecrets)
	}
	// A hand-edited key bound to an http LAN address: a change of trust
	// keeps it, refused.
	service, _, _ = newKeyedToolkit(t, func(settings *ports.Settings) {
		settings.Toolkit = ports.ToolkitSettings{URL: "http://192.168.1.10:8765", APIKey: lanReference, APIKeyFor: "http://192.168.1.10:8765"}
	})
	if err := service.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Trusted: true}); code(err) != errcode.SettingsInsecureTransport {
		t.Errorf("kept: %v", err)
	}
	// Moving there drops the key: allowed.
	service, store, _ = newKeyedToolkit(t, keyFor("https://old.example.com"))
	if err := service.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Consent: true}); err != nil || store.Current().Toolkit.APIKey != "" {
		t.Errorf("moved: %v, %+v", err, store.Current().Toolkit)
	}
}

func TestToolkitKeychainFailures(t *testing.T) {
	service, store, vault := newKeyedToolkit(t, nil)
	vault.setErr = errors.New("locked")
	if err := service.Set(wails.ToolkitChoiceView{APIKey: "k"}); code(err) != errcode.SettingsKeychainUnavailable || store.Current().Toolkit.APIKey != "" {
		t.Errorf("set: %v", err)
	}
	// A previous key that cannot be deleted after the save is logged: the
	// new address is saved, keyless.
	service, store, vault = newKeyedToolkit(t, keyFor("https://old.example.com"))
	vault.memorySecrets[oldRef] = "secret"
	vault.deleteErr = errors.New("locked")
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Errorf("delete: %v", err)
	}
	if toolkit := store.Current().Toolkit; toolkit.URL != "https://new.example.com" || toolkit.APIKey != "" || vault.deletes != 1 {
		t.Errorf("saved %+v, %d deletes", toolkit, vault.deletes)
	}
	none := wails.NewToolkitService(wails.ToolkitDeps{Store: store})
	if err := none.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", APIKey: "k"}); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain: %v", err)
	}
	_, store, _ = newKeyedToolkit(t, keyFor("https://old.example.com"))
	none = wails.NewToolkitService(wails.ToolkitDeps{Store: store})
	if err := none.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain to clear: %v", err)
	}
	if toolkit := store.Current().Toolkit; toolkit.APIKey != oldRef {
		t.Errorf("cleared without a keychain: %+v", toolkit)
	}
	// An address change without a saved key touches no keychain.
	service, _, vault = newKeyedToolkit(t, nil)
	if err := service.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000"}); err != nil || vault.deletes != 0 {
		t.Errorf("%v, %d deletes", err, vault.deletes)
	}
}

// memoryStore is a settings store in memory whose saves can fail.
type memoryStore struct {
	settings ports.Settings
	saveErr  error
}

func (fake *memoryStore) Current() ports.Settings { return fake.settings }

func (fake *memoryStore) Save(settings ports.Settings) error {
	if fake.saveErr != nil {
		return fake.saveErr
	}
	fake.settings = settings
	return nil
}

// TestToolkitKeyOfANewHostNeverReplacesTheOldOne: the key typed for a new
// host goes under that host's reference, so a call holding the previous
// settings reads the previous key until it is deleted, after the save; a
// failed save deletes the new reference and keeps the old one.
func TestToolkitKeyOfANewHostNeverReplacesTheOldOne(t *testing.T) {
	store := &memoryStore{saveErr: errors.New("disk full")}
	keyFor("https://old.example.com")(&store.settings)
	vault := &toolkitVault{memorySecrets: memorySecrets{oldRef: "old-key"}}
	service := wails.NewToolkitService(wails.ToolkitDeps{Store: store, Secrets: vault})
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "new-key"}); code(err) != errcode.SettingsInvalid {
		t.Fatalf("failed save: %v", err)
	}
	if vault.memorySecrets[oldRef] != "old-key" || len(vault.memorySecrets) != 1 || store.settings.Toolkit.APIKey != oldRef {
		t.Errorf("after a failed save: vault %v, settings %+v", vault.memorySecrets, store.settings.Toolkit)
	}
	store.saveErr = nil
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "new-key"}); err != nil {
		t.Fatal(err)
	}
	if vault.memorySecrets[otherRef] != "new-key" || len(vault.memorySecrets) != 1 || store.settings.Toolkit.APIKey != otherRef {
		t.Errorf("after the save: vault %v, settings %+v", vault.memorySecrets, store.settings.Toolkit)
	}
	// A new key on the same host replaces it under the same reference,
	// deleting nothing (two deletes so far: the failed save's, the old key).
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "newer"}); err != nil {
		t.Fatal(err)
	}
	if vault.memorySecrets[otherRef] != "newer" || len(vault.memorySecrets) != 1 || vault.deletes != 2 {
		t.Errorf("same host: vault %v, %d deletes", vault.memorySecrets, vault.deletes)
	}
}

// TestToolkitNeverTouchesAnotherProvidersKey: a configuration naming
// another provider's reference for the toolkit (a hand edit) never has
// that reference written or deleted.
func TestToolkitNeverTouchesAnotherProvidersKey(t *testing.T) {
	store := &memoryStore{}
	store.settings.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com", APIKey: "provider/openai", APIKeyFor: "https://old.example.com"}
	vault := &toolkitVault{memorySecrets: memorySecrets{"provider/openai": "sk-openai"}}
	service := wails.NewToolkitService(wails.ToolkitDeps{Store: store, Secrets: vault})
	if service.View().HasKey {
		t.Error("another provider's reference is shown as the toolkit's key")
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	store.settings.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com", APIKey: "provider/openai", APIKeyFor: "https://old.example.com"}
	if err := service.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil {
		t.Fatal(err)
	}
	if vault.memorySecrets["provider/openai"] != "sk-openai" || store.settings.Toolkit.APIKey != "" {
		t.Errorf("vault %v, settings %+v", vault.memorySecrets, store.settings.Toolkit)
	}
}
