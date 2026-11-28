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

const toolkitRef = ports.SecretRef("provider/kleia_toolkit")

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
		s.Toolkit = ports.ToolkitSettings{URL: url, APIKey: toolkitRef, APIKeyFor: url}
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
	if s.Toolkit.APIKey != toolkitRef || s.Toolkit.APIKeyFor != "https://old.example.com" || v.memSecrets[toolkitRef] != "secret" {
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
	v.memSecrets[toolkitRef] = "secret"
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
	v.memSecrets[toolkitRef] = "secret"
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
	if tk := store.Current().Toolkit; tk.APIKeyFor != "https://other.example.com" || v.memSecrets[toolkitRef] != "k2" {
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
		s.Toolkit = ports.ToolkitSettings{URL: "http://192.168.1.10:8765", APIKey: toolkitRef, APIKeyFor: "http://192.168.1.10:8765"}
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

func TestToolkitKeychainFailuresSaveNothing(t *testing.T) {
	svc, store, v := newKeyedToolkit(t, nil)
	v.setErr = errors.New("locked")
	if err := svc.Set(wails.ToolkitChoiceView{APIKey: "k"}); code(err) != errcode.SettingsKeychainUnavailable || store.Current().Toolkit.APIKey != "" {
		t.Errorf("set: %v", err)
	}
	svc, store, v = newKeyedToolkit(t, keyFor("https://old.example.com"))
	v.deleteErr = errors.New("locked")
	if err := svc.Set(wails.ToolkitChoiceView{URL: "https://new.example.com", Consent: true}); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("delete: %v", err)
	}
	if tk := store.Current().Toolkit; tk.URL != "https://old.example.com" || tk.APIKey != toolkitRef {
		t.Errorf("saved %+v", tk)
	}
	none := wails.NewToolkitService(wails.ToolkitDeps{Store: store})
	if err := none.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", APIKey: "k"}); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain: %v", err)
	}
	if err := none.Set(wails.ToolkitChoiceView{URL: "https://old.example.com", ClearKey: true}); code(err) != errcode.SettingsKeychainUnavailable {
		t.Errorf("no keychain to clear: %v", err)
	}
	// An address change without a saved key touches no keychain.
	svc, _, v = newKeyedToolkit(t, nil)
	if err := svc.Set(wails.ToolkitChoiceView{URL: "http://localhost:9000"}); err != nil || v.deletes != 0 {
		t.Errorf("%v, %d deletes", err, v.deletes)
	}
}
