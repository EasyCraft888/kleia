package module_test

import (
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

type manifestOnly module.Manifest

func (m manifestOnly) Manifest() module.Manifest { return module.Manifest(m) }

func TestInvalidConfigHasFieldErrors(t *testing.T) {
	man := module.Manifest{
		ID: "notes", ConfigSchema: json.RawMessage(`{"type":"object","properties":{"days":{"type":"integer","minimum":1}}}`),
		EnabledByDefault: true,
	}
	st := module.Resolve([]module.Module{manifestOnly(man)}, ports.Settings{Modules: map[string]ports.ModuleConfig{
		"notes": {Enabled: true, Config: json.RawMessage(`{"days":0}`)},
	}})[0]
	if st.Enabled || st.Error == nil || st.Error.Code != errcode.SettingsInvalidConfig || len(st.Error.Fields) != 1 ||
		st.Error.Fields[0].InstancePath != "/days" || st.Error.Fields[0].Keyword != "minimum" {
		t.Fatalf("%+v", st.Error)
	}
	fields, err := module.Validate(man, json.RawMessage(`{"days":3}`))
	if err != nil || fields != nil {
		t.Errorf("valid config: %v %v", fields, err)
	}
}

func TestSchemaOutsideTheSubsetIsRefusedAtLoad(t *testing.T) {
	man := module.Manifest{
		ID: "odd", ConfigSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string","oneOf":[]}}}`),
		EnabledByDefault: true,
	}
	st := module.Resolve([]module.Module{manifestOnly(man)}, ports.Settings{})[0]
	if st.Enabled || st.Error == nil || st.Error.Code != errcode.FormUnsupportedSchema || st.Error.Params["keyword"] != "oneOf" {
		t.Fatalf("%+v / %q", st.Error, st.Problem)
	}
}
