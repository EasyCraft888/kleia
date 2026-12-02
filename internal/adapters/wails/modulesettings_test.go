package wails_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type manifests []module.Manifest

func (catalog manifests) Manifests() []module.Manifest { return catalog }

func (manifests) Tester(string) module.AccountTester { return nil }

var docker = module.Manifest{
	ID: "docker", Version: "1.2.0",
	ConfigSchema: json.RawMessage(`{"type":"object","required":["host","token"],"properties":{
		"host":{"type":"string","minLength":1},
		"retention":{"type":"integer","minimum":1,"maximum":365},
		"token":{"type":"string","format":"password"}}}`),
	DefaultConfig:    json.RawMessage(`{"host":"unix:///var/run/docker.sock"}`),
	EnabledByDefault: true,
}

func TestModuleSettings(t *testing.T) {
	ctx := context.Background()
	service, store, secrets, _ := newSettingsWith(t, manifests{docker})

	pages := service.Modules(ctx)
	if len(pages) != 1 || pages[0].ID != "docker" || pages[0].Secrets["/token"] {
		t.Fatalf("pages %+v", pages)
	}

	err := service.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"","retention":0}`), true)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsInvalidConfig || len(coded.Fields) < 3 {
		t.Fatalf("errors %v", err)
	}

	if err := service.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"tcp://x","retention":30,"token":"s3cr3t-value"}`), true); err != nil {
		t.Fatal(err)
	}
	if secrets["module/docker/token"] != "s3cr3t-value" {
		t.Errorf("keychain %v", secrets)
	}
	config := string(store.Current().Modules["docker"].Config)
	if strings.Contains(config, "s3cr3t") || !strings.Contains(config, "tcp://x") {
		t.Errorf("config file holds %s", config)
	}
	// An empty secret keeps the stored one.
	if err := service.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"tcp://y","token":""}`), false); err != nil {
		t.Fatal(err)
	}
	pages = service.Modules(ctx)
	if !pages[0].Secrets["/token"] || pages[0].Enabled || strings.Contains(string(pages[0].Config), "s3cr3t") {
		t.Errorf("page %+v", pages[0])
	}
}

// TestSavingAModuleKeepsItsAccounts: the module page saves the module's own
// configuration; its accounts (ADR 0019) are left as they are.
func TestSavingAModuleKeepsItsAccounts(t *testing.T) {
	ctx := context.Background()
	mail := module.Manifest{
		ID: "email", ConfigSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`),
		AccountKinds: map[string]json.RawMessage{"imap_smtp": json.RawMessage(`{"type":"object"}`)},
	}
	service, store, _, _ := newSettingsWith(t, manifests{mail})
	settings := store.Current()
	settings.Modules = map[string]ports.ModuleConfig{"email": {Enabled: true, Accounts: map[string]ports.AccountConfig{
		"work": {Kind: "imap_smtp", Config: json.RawMessage(`{"username":"a"}`)},
	}}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveModuleConfig(ctx, "email", json.RawMessage(`{}`), false); err != nil {
		t.Fatal(err)
	}
	got := store.Current().Modules["email"]
	if got.Enabled || got.Accounts["work"].Kind != "imap_smtp" || !strings.Contains(string(got.Accounts["work"].Config), `"a"`) {
		t.Errorf("module = %+v", got)
	}
}

// TestModuleViewHidesHandWrittenSecrets: a module secret written by hand in
// config.yaml never reaches the webview.
func TestModuleViewHidesHandWrittenSecrets(t *testing.T) {
	ctx := context.Background()
	service, store, _, _ := newSettingsWith(t, manifests{docker})
	settings := store.Current()
	settings.Modules = map[string]ports.ModuleConfig{"docker": {Enabled: true, Config: json.RawMessage(`{"host":"tcp://x","token":"hand-written"}`)}}
	if err := store.Save(settings); err != nil {
		t.Fatal(err)
	}
	config := string(service.Modules(ctx)[0].Config)
	if strings.Contains(config, "hand-written") || !strings.Contains(config, "tcp://x") {
		t.Errorf("module config sent to the webview: %s", config)
	}
}
