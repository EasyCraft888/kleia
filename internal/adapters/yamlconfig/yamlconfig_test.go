package yamlconfig_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Config = (*yamlconfig.Store)(nil)

const valid = `version: 1
default_model: claude-opus-5-5
providers:
  - id: anthropic
    kind: anthropic
    api_key: provider/anthropic
    models: [claude-opus-5-5]
  - id: lmstudio
    kind: openai
    base_url: http://localhost:1234/v1
permissions:
  - pattern: "files.*"
    level: auto
  - pattern: files.delete
    level: confirm
allowed_folders: [~/Documents]
modules:
  files:
    config:
      max_size: 10
  email:
    enabled: false
notifications:
  native: false
  sources: {email: true}
budget:
  monthly_limit: 20
  currency: EUR
pricing:
  - {provider: anthropic, model: "claude-*", input: 3, output: 15}
`

func write(t *testing.T, content string) *yamlconfig.Store {
	t.Helper()
	directories := appdirs.In(t.TempDir())
	if err := os.MkdirAll(directories.Config, 0o700); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(directories.ConfigFile(), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return yamlconfig.New(directories.ConfigFile())
}

// loadApproved loads the file then confirms the external change,
// as the user would on first start.
func loadApproved(t *testing.T, store *yamlconfig.Store) ports.Settings {
	t.Helper()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Pending(); !ok {
		return store.Current()
	}
	settings, err := store.Approve()
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestLoadValidFile(t *testing.T) {
	settings := loadApproved(t, write(t, valid))
	if settings.SafeMode || settings.DefaultModel != "claude-opus-5-5" || len(settings.Providers) != 2 || settings.Providers[0].APIKey != "provider/anthropic" {
		t.Errorf("configuration = %+v", settings)
	}
	if len(settings.Permissions) != 2 || settings.Permissions[1].Level != ports.LevelConfirm {
		t.Errorf("permissions = %+v", settings.Permissions)
	}
	if !settings.Modules["files"].Enabled || string(settings.Modules["files"].Config) != `{"max_size":10}` || settings.Modules["email"].Enabled {
		t.Errorf("modules = %+v", settings.Modules)
	}
	if settings.Notifications.Native || !settings.Notifications.Sources["email"] || settings.Budget.MonthlyLimit != 20 {
		t.Errorf("notifications %+v, budget %+v", settings.Notifications, settings.Budget)
	}
	if len(settings.Pricing) != 1 || settings.Pricing[0] != (ports.PriceRule{Provider: "anthropic", Model: "claude-*", InputPerM: 3, OutputPerM: 15}) {
		t.Errorf("grille de prix = %+v", settings.Pricing)
	}
}

func TestMissingFileGivesDefaults(t *testing.T) {
	settings, err := write(t, "").Load(context.Background())
	if err != nil || settings.SafeMode || len(settings.Providers) != 0 || len(settings.Permissions) != 0 {
		t.Fatalf("%+v, %v", settings, err)
	}
}

func TestInvalidFileStartsInSafeMode(t *testing.T) {
	cases := map[string]struct{ content, want string }{
		"syntax":          {"providers: [\n", "syntax"},
		"unknown key":     {"providerz: []\n", "providerz"},
		"provider type":   {"providers:\n  - id: x\n    kind: mistral\n", `unknown kind "mistral"`},
		"missing url":     {"providers:\n  - id: lm\n    kind: openai\n", "base_url is missing"},
		"duplicate id":    {"providers:\n  - {id: a, kind: anthropic}\n  - {id: a, kind: anthropic}\n", "duplicate id"},
		"invalid pattern": {"permissions:\n  - {pattern: 'files*', level: auto}\n", "permissions[0]"},
		"invalid level":   {"permissions:\n  - {pattern: files.delete, level: always}\n", "invalid level"},
		"version":         {"version: 9\n", "version 9"},
		"negative budget": {"budget: {monthly_limit: -1}\n", "positive"},
		"negative price":  {"providers:\n  - {id: a, kind: anthropic}\npricing:\n  - {provider: a, model: x, input: -1, output: 1}\n", "prices must be positive"},
		"orphan price":    {"pricing:\n  - {provider: b, model: x, input: 1, output: 1}\n", `unknown provider "b"`},
		"key reference":   {"providers:\n  - {id: a, kind: anthropic, api_key: 'my key'}\n", "reference to the keyring"},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			settings, err := write(t, testCase.content).Load(context.Background())
			var invalid *yamlconfig.InvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %v", err)
			}
			if !strings.Contains(err.Error(), testCase.want) || !strings.Contains(err.Error(), "config.yaml") {
				t.Errorf("unclear message: %v", err)
			}
			if !settings.SafeMode || len(settings.Providers) != 0 || len(settings.AllowedFolders) != 0 || len(settings.Permissions) != 0 {
				t.Errorf("safe mode expected: %+v", settings)
			}
		})
	}
}

func TestPlainKeyIsRefusedWithoutBeingRepeated(t *testing.T) {
	key := "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	_, err := write(t, "providers:\n  - id: a\n    kind: anthropic\n    api_key: "+key+"\n").Load(context.Background())
	if err == nil || !strings.Contains(err.Error(), "line 4") || !strings.Contains(err.Error(), "clear text") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "ABCDEFGH") {
		t.Error("the message reproduces the key")
	}
}

func TestSettingsAreFrozen(t *testing.T) {
	store := write(t, valid)
	settings := loadApproved(t, store)
	settings.Providers[0].ID = "modified"
	settings.Permissions[0].Level = ports.LevelForbidden
	settings.Modules["files"] = ports.ModuleConfig{}
	settings.AllowedFolders[0] = "/"
	settings.Budget.MonthlyLimit = 1e9
	settings.Pricing[0].InputPerM = 0
	again := store.Current()
	if again.Providers[0].ID != "anthropic" || again.Permissions[0].Level != ports.LevelAuto ||
		!again.Modules["files"].Enabled || again.AllowedFolders[0] != "~/Documents" || again.Budget.MonthlyLimit != 20 || again.Pricing[0].InputPerM != 3 {
		t.Errorf("the loaded configuration was modified: %+v", again)
	}
}

func TestFileLivesInUserConfigDir(t *testing.T) {
	directories, err := appdirs.Default()
	if err != nil {
		t.Skip(err)
	}
	base, _ := os.UserConfigDir()
	if got := yamlconfig.New(directories.ConfigFile()).Path(); filepath.Dir(filepath.Dir(got)) != base {
		t.Errorf("file outside os.UserConfigDir: %s", got)
	}
}
