package wails_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
)

type manifests []module.Manifest

func (m manifests) Manifests() []module.Manifest { return m }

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
	svc, store, secrets, _ := newSettingsWith(t, manifests{docker})

	pages := svc.Modules(ctx)
	if len(pages) != 1 || pages[0].ID != "docker" || pages[0].Secrets["/token"] {
		t.Fatalf("pages %+v", pages)
	}

	err := svc.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"","retention":0}`), true)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsInvalidConfig || len(coded.Fields) < 3 {
		t.Fatalf("errors %v", err)
	}

	if err := svc.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"tcp://x","retention":30,"token":"s3cr3t-value"}`), true); err != nil {
		t.Fatal(err)
	}
	if secrets["module/docker/token"] != "s3cr3t-value" {
		t.Errorf("keychain %v", secrets)
	}
	cfg := string(store.Current().Modules["docker"].Config)
	if strings.Contains(cfg, "s3cr3t") || !strings.Contains(cfg, "tcp://x") {
		t.Errorf("config file holds %s", cfg)
	}
	// An empty secret keeps the stored one.
	if err := svc.SaveModuleConfig(ctx, "docker", json.RawMessage(`{"host":"tcp://y","token":""}`), false); err != nil {
		t.Fatal(err)
	}
	pages = svc.Modules(ctx)
	if !pages[0].Secrets["/token"] || pages[0].Enabled || strings.Contains(string(pages[0].Config), "s3cr3t") {
		t.Errorf("page %+v", pages[0])
	}
}
