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
	oldRef   = ports.ToolkitKeyRef("https://old.example.com")
	otherRef = ports.ToolkitKeyRef("https://other.example.com")
	lanRef   = ports.ToolkitKeyRef("http://192.168.1.10:8765")
)

// toolkitVault is a keychain whose writes can fail.
type toolkitVault struct {
	memSecrets
	setErr, deleteErr error
	deletes           int
}

func (v *toolkitVault) Set(ctx context.Context, ref ports.SecretRef, value string) error {
	if v.setErr != nil {
		return v.setErr
	}
	return v.memSecrets.Set(ctx, ref, value)
}

func (v *toolkitVault) Delete(ctx context.Context, ref ports.SecretRef) error {
	v.deletes++
	if v.deleteErr != nil {
		return v.deleteErr
	}
	return v.memSecrets.Delete(ctx, ref)
}

func newKeyedToolkit(t *testing.T, change func(*ports.Settings)) (*wails.ToolkitService, *yamlconfig.Store, *toolkitVault) {
	t.Helper()
	store := yamlconfig.New(filepath.Join(t.TempDir(), "config.yaml"))
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	if change != nil {
		change(&s)
	}
	if err := store.Save(s); err != nil {
		t.Fatal(err)
	}
	v := &toolkitVault{memSecrets: memSecrets{}}
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	return wails.NewToolkitService(wails.ToolkitDeps{Store: store, Now: func() time.Time { return now }, Secrets: v}), store, v
}

// keyFor saves a key for url in the settings (and the vault, by the caller).
func keyFor(url string) func(*ports.Settings) {
	return func(s *ports.Settings) {
		usingTheToolkit(s)
		s.Toolkit = ports.ToolkitSettings{URL: url, APIKey: ports.ToolkitKeyRef(url), APIKeyFor: url}
	}
}

func TestToolkitKeyTypedAloneKeepsTheConsents(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, usingTheToolkit)
	if svc.View().HasKey {
		t.Fatal("a key before any was saved")
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", APIKey: "  secret  "}); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	if s.Toolkit.APIKey != oldRef || s.Toolkit.APIKeyFor != "https://old.example.com" || v.memSecrets[oldRef] != "secret" {
		t.Fatalf("saved %+v, vault %v", s.Toolkit, v.memSecrets)
	}
	if s.Transcription.ConsentedAt.IsZero() || s.Knowledge.Embedder.ConsentedAt.IsZero() {
		t.Error("a key change withdrew the consents")
	}
	if !svc.View().HasKey {
		t.Error("the section shows no key")
	}
}

func TestToolkitKeyAndClearAtOnceIsRefused(t *testing.T) {
	svc, _, v := newKeyedToolkit(t, nil)
	err := svc.Set(wails.ToolkitChoiceView{APIKey: "k", ClearKey: true})
	if code(err) != errcode.SettingsInvalid || len(v.memSecrets) != 0 {
		t.Errorf("%v, vault %v", err, v.memSecrets)
	}
}

func TestToolkitClearKey(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, keyFor("https://old.example.com"))
	v.memSecrets[oldRef] = "secret"
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil {
		t.Fatal(err)
	}
	if tk := store.Current().Toolkit; tk.APIKey != "" || tk.APIKeyFor != "" || len(v.memSecrets) != 0 || svc.View().HasKey {
		t.Errorf("saved %+v, vault %v", tk, v.memSecrets)
	}
	// Clearing a key already gone from the keychain is fine.
	svc, store, v = newKeyedToolkit(t, keyFor("https://old.example.com"))
	v.deleteErr = fmt.Errorf("keychain: %w", ports.ErrSecretNotFound)
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil || store.Current().Toolkit.APIKey != "" {
		t.Errorf("%v, %+v", err, store.Current().Toolkit)
	}
}

func TestToolkitNewAddressDeletesTheKey(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, keyFor("https://old.example.com"))
	v.memSecrets[oldRef] = "secret"
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	s := store.Current()
	if s.Toolkit.APIKey != "" || s.Toolkit.APIKeyFor != "" || len(v.memSecrets) != 0 {
		t.Errorf("saved %+v, vault %v", s.Toolkit, v.memSecrets)
	}
	if !s.Transcription.ConsentedAt.Equal(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("consents not renewed: %+v", s.Transcription)
	}
	// A key typed with the new address is bound to it.
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://other.example.com/", Consent: true, APIKey: "k2"}); err != nil {
		t.Fatal(err)
	}
	if tk := store.Current().Toolkit; tk.APIKey != otherRef || tk.APIKeyFor != "https://other.example.com" || v.memSecrets[otherRef] != "k2" {
		t.Errorf("saved %+v, vault %v", tk, v.memSecrets)
	}
	// The same endpoint written differently keeps it.
	if err := svc.Set(wails.ToolkitChoiceView{URL: "HTTPS://OTHER.example.com", Consent: true}); err != nil || !svc.View().HasKey {
		t.Errorf("%v, view %+v", err, svc.View())
	}
}

func TestToolkitKeyOverPlainHTTPOffLoopbackIsRefused(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, nil)
	err := svc.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Trusted: true, APIKey: "k"})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInsecureTransport || c.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("typed: %v", err)
	}
	if len(v.memSecrets) != 0 || store.Current().Toolkit != (ports.ToolkitSettings{}) {
		t.Errorf("saved %+v, vault %v", store.Current().Toolkit, v.memSecrets)
	}
	// A hand-edited key bound to an http LAN address: a change of trust
	// keeps it, refused.
	svc, _, _ = newKeyedToolkit(t, func(s *ports.Settings) {
		s.Toolkit = ports.ToolkitSettings{URL: "http://192.168.1.10:8765", APIKey: lanRef, APIKeyFor: "http://192.168.1.10:8765"}
	})
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Trusted: true}); code(err) != errcode.SettingsInsecureTransport {
		t.Errorf("kept: %v", err)
	}
	// Moving there drops the key: allowed.
	svc, store, _ = newKeyedToolkit(t, keyFor("https://old.example.com"))
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://192.168.1.10:8765", Consent: true}); err != nil || store.Current().Toolkit.APIKey != "" {
		t.Errorf("moved: %v, %+v", err, store.Current().Toolkit)
	}
}

func TestToolkitKeychainFailures(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, nil)
	v.setErr = errors.New("locked")
	if err := svc.Set(wails.ToolkitChoiceView{APIKey: "k"}); code(err) != errcode.SettingsKeychainUnavailable || store.Current().Toolkit.APIKey != "" {
		t.Errorf("set: %v", err)
	}
	// A previous key that cannot be deleted after the save is logged: the
	// new address is saved, keyless.
	svc, store, v = newKeyedToolkit(t, keyFor("https://old.example.com"))
	v.memSecrets[oldRef] = "secret"
	v.deleteErr = errors.New("locked")
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Errorf("delete: %v", err)
	}
	if tk := store.Current().Toolkit; tk.URL != "https://new.example.com" || tk.APIKey != "" || v.deletes != 1 {
		t.Errorf("saved %+v, %d deletes", tk, v.deletes)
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
	if tk := store.Current().Toolkit; tk.APIKey != oldRef {
		t.Errorf("cleared without a keychain: %+v", tk)
	}
	// An address change without a saved key touches no keychain.
	svc, _, v = newKeyedToolkit(t, nil)
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000"}); err != nil || v.deletes != 0 {
		t.Errorf("%v, %d deletes", err, v.deletes)
	}
}

// memStore is a settings store in memory whose saves can fail.
type memStore struct {
	s       ports.Settings
	saveErr error
}

func (m *memStore) Current() ports.Settings { return m.s }

func (m *memStore) Save(s ports.Settings) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.s = s
	return nil
}

// TestToolkitKeyOfANewHostNeverReplacesTheOldOne: the key typed for a new
// host goes under that host's reference, so a call holding the previous
// settings reads the previous key until it is deleted, after the save; a
// failed save deletes the new reference and keeps the old one.
func TestToolkitKeyOfANewHostNeverReplacesTheOldOne(t *testing.T) {
	store := &memStore{saveErr: errors.New("disk full")}
	keyFor("https://old.example.com")(&store.s)
	v := &toolkitVault{memSecrets: memSecrets{oldRef: "old-key"}}
	svc := wails.NewToolkitService(wails.ToolkitDeps{Store: store, Secrets: v})
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "new-key"}); code(err) != errcode.SettingsInvalid {
		t.Fatalf("failed save: %v", err)
	}
	if v.memSecrets[oldRef] != "old-key" || len(v.memSecrets) != 1 || store.s.Toolkit.APIKey != oldRef {
		t.Errorf("after a failed save: vault %v, settings %+v", v.memSecrets, store.s.Toolkit)
	}
	store.saveErr = nil
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "new-key"}); err != nil {
		t.Fatal(err)
	}
	if v.memSecrets[otherRef] != "new-key" || len(v.memSecrets) != 1 || store.s.Toolkit.APIKey != otherRef {
		t.Errorf("after the save: vault %v, settings %+v", v.memSecrets, store.s.Toolkit)
	}
	// A new key on the same host replaces it under the same reference,
	// deleting nothing (two deletes so far: the failed save's, the old key).
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://other.example.com", Consent: true, APIKey: "newer"}); err != nil {
		t.Fatal(err)
	}
	if v.memSecrets[otherRef] != "newer" || len(v.memSecrets) != 1 || v.deletes != 2 {
		t.Errorf("same host: vault %v, %d deletes", v.memSecrets, v.deletes)
	}
}

// TestToolkitNeverTouchesAnotherProvidersKey: a configuration naming
// another provider's reference for the toolkit (a hand edit) never has
// that reference written or deleted.
func TestToolkitNeverTouchesAnotherProvidersKey(t *testing.T) {
	store := &memStore{}
	store.s.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com", APIKey: "provider/openai", APIKeyFor: "https://old.example.com"}
	v := &toolkitVault{memSecrets: memSecrets{"provider/openai": "sk-openai"}}
	svc := wails.NewToolkitService(wails.ToolkitDeps{Store: store, Secrets: v})
	if svc.View().HasKey {
		t.Error("another provider's reference is shown as the toolkit's key")
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); err != nil {
		t.Fatal(err)
	}
	store.s.Toolkit = ports.ToolkitSettings{URL: "https://old.example.com", APIKey: "provider/openai", APIKeyFor: "https://old.example.com"}
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); err != nil {
		t.Fatal(err)
	}
	if v.memSecrets["provider/openai"] != "sk-openai" || store.s.Toolkit.APIKey != "" {
		t.Errorf("vault %v, settings %+v", v.memSecrets, store.s.Toolkit)
	}
}
