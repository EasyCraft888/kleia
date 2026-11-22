package module_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type fake struct{ m module.Manifest }

func (f fake) Manifest() module.Manifest { return f.m }

var files = fake{module.Manifest{
	ID: "files", Version: "1.0.0", EnabledByDefault: true,
	ConfigSchema: json.RawMessage(`{
		"type": "object",
		"properties": {
			"max_size_mb": {"type": "integer", "minimum": 1},
			"index_content": {"type": "boolean"}
		},
		"additionalProperties": false
	}`),
	DefaultConfig: json.RawMessage(`{"max_size_mb": 10}`),
}}

func settings(id string, enabled bool, cfg string) ports.Settings {
	s := ports.Settings{Modules: map[string]ports.ModuleConfig{}}
	if id != "" {
		s.Modules[id] = ports.ModuleConfig{Enabled: enabled, Config: json.RawMessage(cfg)}
	}
	return s
}

func TestDefaultConfiguration(t *testing.T) {
	st := module.Resolve([]module.Module{files}, settings("", false, ""))[0]
	if !st.Enabled || st.Problem != "" || string(st.Config) != `{"max_size_mb": 10}` {
		t.Errorf("état = %+v", st)
	}
}

func TestValidUserConfiguration(t *testing.T) {
	st := module.Resolve([]module.Module{files}, settings("files", true, `{"max_size_mb": 50, "index_content": true}`))[0]
	if !st.Enabled || st.Problem != "" || !strings.Contains(string(st.Config), "50") {
		t.Errorf("état = %+v", st)
	}
	if st := module.Resolve([]module.Module{files}, settings("files", false, ``))[0]; st.Enabled || st.Problem != "" {
		t.Errorf("désactivé par l'utilisateur : %+v", st)
	}
}

func TestInvalidConfigurationDisablesModule(t *testing.T) {
	cases := map[string]string{
		`{"max_size_mb": "dix"}`: "/max_size_mb",
		`{"max_size_mb": 0}`:     "/max_size_mb",
		`{"inconnu": true}`:      "inconnu",
	}
	for cfg, field := range cases {
		st := module.Resolve([]module.Module{files}, settings("files", true, cfg))[0]
		if st.Enabled {
			t.Errorf("%s : module actif malgré une configuration non conforme", cfg)
		}
		if !strings.Contains(st.Problem, "module files désactivé") || !strings.Contains(st.Problem, "modules.files.config") || !strings.Contains(st.Problem, field) {
			t.Errorf("%s : message peu clair : %q", cfg, st.Problem)
		}
	}
}

func TestEachModuleMustDeclareSchema(t *testing.T) {
	noSchema := fake{module.Manifest{ID: "notes", EnabledByDefault: true}}
	badSchema := fake{module.Manifest{ID: "todo", EnabledByDefault: true, ConfigSchema: json.RawMessage(`{"type": 3}`)}}
	badID := fake{module.Manifest{ID: "Mauvais ID", ConfigSchema: json.RawMessage(`{}`)}}
	for _, st := range module.Resolve([]module.Module{noSchema, badSchema, badID, files}, settings("", false, "")) {
		if st.ID == "files" {
			if !st.Enabled {
				t.Error("un module défaillant ne doit pas désactiver les autres")
			}
			continue
		}
		if st.Enabled || st.Problem == "" {
			t.Errorf("%s : %+v", st.ID, st)
		}
	}
}

func TestSecretRef(t *testing.T) {
	for pointer, want := range map[string]ports.SecretRef{
		"/api_key":         "module/websearch/api_key",
		"api_key":          "module/websearch/api_key",
		"/account/api_key": "module/websearch/account.api_key",
	} {
		if got := module.SecretRef("websearch", pointer); got != want {
			t.Errorf("SecretRef(websearch, %q) = %q, want %q", pointer, got, want)
		}
	}
}
