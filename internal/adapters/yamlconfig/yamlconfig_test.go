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
	dirs := appdirs.In(t.TempDir())
	if err := os.MkdirAll(dirs.Config, 0o700); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(dirs.ConfigFile(), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return yamlconfig.New(dirs.ConfigFile())
}

// loadApproved charge le fichier puis confirme la modification externe,
// comme le ferait l'utilisateur au premier démarrage.
func loadApproved(t *testing.T, store *yamlconfig.Store) ports.Settings {
	t.Helper()
	if _, err := store.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Pending(); !ok {
		return store.Current()
	}
	s, err := store.Approve()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLoadValidFile(t *testing.T) {
	s := loadApproved(t, write(t, valid))
	if s.SafeMode || s.DefaultModel != "claude-opus-5-5" || len(s.Providers) != 2 || s.Providers[0].APIKey != "provider/anthropic" {
		t.Errorf("configuration = %+v", s)
	}
	if len(s.Permissions) != 2 || s.Permissions[1].Level != ports.LevelConfirm {
		t.Errorf("permissions = %+v", s.Permissions)
	}
	if !s.Modules["files"].Enabled || string(s.Modules["files"].Config) != `{"max_size":10}` || s.Modules["email"].Enabled {
		t.Errorf("modules = %+v", s.Modules)
	}
	if s.Notifications.Native || !s.Notifications.Sources["email"] || s.Budget.MonthlyLimit != 20 {
		t.Errorf("notifications %+v, budget %+v", s.Notifications, s.Budget)
	}
	if len(s.Pricing) != 1 || s.Pricing[0] != (ports.PriceRule{Provider: "anthropic", Model: "claude-*", InputPerM: 3, OutputPerM: 15}) {
		t.Errorf("grille de prix = %+v", s.Pricing)
	}
}

func TestMissingFileGivesDefaults(t *testing.T) {
	s, err := write(t, "").Load(context.Background())
	if err != nil || s.SafeMode || len(s.Providers) != 0 || len(s.Permissions) != 0 {
		t.Fatalf("%+v, %v", s, err)
	}
}

func TestInvalidFileStartsInSafeMode(t *testing.T) {
	cases := map[string]struct{ content, want string }{
		"syntaxe":         {"providers: [\n", "syntaxe"},
		"clé inconnue":    {"providerz: []\n", "providerz"},
		"type de fourn.":  {"providers:\n  - id: x\n    kind: mistral\n", `kind "mistral" inconnu`},
		"url manquante":   {"providers:\n  - id: lm\n    kind: openai\n", "base_url manquante"},
		"id en double":    {"providers:\n  - {id: a, kind: anthropic}\n  - {id: a, kind: anthropic}\n", "en double"},
		"motif invalide":  {"permissions:\n  - {pattern: 'files*', level: auto}\n", "permissions[0]"},
		"niveau invalide": {"permissions:\n  - {pattern: files.delete, level: toujours}\n", "niveau invalide"},
		"version":         {"version: 9\n", "version 9"},
		"budget négatif":  {"budget: {monthly_limit: -1}\n", "positif"},
		"prix négatif":    {"providers:\n  - {id: a, kind: anthropic}\npricing:\n  - {provider: a, model: x, input: -1, output: 1}\n", "prix doivent être positifs"},
		"prix orphelin":   {"pricing:\n  - {provider: b, model: x, input: 1, output: 1}\n", `fournisseur "b" inconnu`},
		"référence clé":   {"providers:\n  - {id: a, kind: anthropic, api_key: 'ma clé'}\n", "référence vers le coffre-fort"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := write(t, c.content).Load(context.Background())
			var invalid *yamlconfig.InvalidError
			if !errors.As(err, &invalid) {
				t.Fatalf("erreur = %v", err)
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "config.yaml") {
				t.Errorf("message peu clair : %v", err)
			}
			if !s.SafeMode || len(s.Providers) != 0 || len(s.AllowedFolders) != 0 || len(s.Permissions) != 0 {
				t.Errorf("mode sûr attendu : %+v", s)
			}
		})
	}
}

func TestPlainKeyIsRefusedWithoutBeingRepeated(t *testing.T) {
	key := "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	_, err := write(t, "providers:\n  - id: a\n    kind: anthropic\n    api_key: "+key+"\n").Load(context.Background())
	if err == nil || !strings.Contains(err.Error(), "ligne 4") || !strings.Contains(err.Error(), "en clair") {
		t.Fatalf("erreur = %v", err)
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "ABCDEFGH") {
		t.Error("le message reproduit la clé")
	}
}

func TestSettingsAreFrozen(t *testing.T) {
	store := write(t, valid)
	s := loadApproved(t, store)
	s.Providers[0].ID = "modifié"
	s.Permissions[0].Level = ports.LevelForbidden
	s.Modules["files"] = ports.ModuleConfig{}
	s.AllowedFolders[0] = "/"
	s.Budget.MonthlyLimit = 1e9
	s.Pricing[0].InputPerM = 0
	again := store.Current()
	if again.Providers[0].ID != "anthropic" || again.Permissions[0].Level != ports.LevelAuto ||
		!again.Modules["files"].Enabled || again.AllowedFolders[0] != "~/Documents" || again.Budget.MonthlyLimit != 20 || again.Pricing[0].InputPerM != 3 {
		t.Errorf("la configuration chargée a été modifiée : %+v", again)
	}
}

func TestFileLivesInUserConfigDir(t *testing.T) {
	dirs, err := appdirs.Default()
	if err != nil {
		t.Skip(err)
	}
	base, _ := os.UserConfigDir()
	if got := yamlconfig.New(dirs.ConfigFile()).Path(); filepath.Dir(filepath.Dir(got)) != base {
		t.Errorf("fichier hors de os.UserConfigDir : %s", got)
	}
}
