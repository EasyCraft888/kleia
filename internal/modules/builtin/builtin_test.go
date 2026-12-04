package builtin_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func manifest(id string, byDefault bool) module.Manifest {
	return module.Manifest{
		ID:               id,
		ConfigSchema:     json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}}}`),
		DefaultConfig:    json.RawMessage(`{}`),
		EnabledByDefault: byDefault,
	}
}

// catalog builds a catalog of the module "alpha" (off by default, tools
// alpha.one and alpha.two) and "beta" (on by default, tool beta.one), next
// to a core tool "core.keep" that the catalog never touches.
func catalog(t *testing.T) (*builtin.Catalog, *registry.Registry) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	if err := tools.Register(env.Wrap(t, commandtest.NewHandler("core.keep"))); err != nil {
		t.Fatal(err)
	}
	c := builtin.New(tools,
		builtin.Module{Manifest: manifest("alpha", false), Commands: []*command.Command{
			env.Wrap(t, commandtest.NewHandler("alpha.one")), env.Wrap(t, commandtest.NewHandler("alpha.two")),
		}},
		builtin.Module{Manifest: manifest("beta", true), Commands: []*command.Command{
			env.Wrap(t, commandtest.NewHandler("beta.one")),
		}},
	)
	return c, tools
}

func settings(modules map[string]ports.ModuleConfig) ports.Settings {
	return ports.Settings{Modules: modules}
}

func expectTools(t *testing.T, tools *registry.Registry, want ...string) {
	t.Helper()
	if got := tools.Names(); !slices.Equal(got, want) {
		t.Fatalf("registered tools %v, want %v", got, want)
	}
}

func TestManifests(t *testing.T) {
	c, _ := catalog(t)
	var ids []string
	for _, m := range c.Manifests() {
		ids = append(ids, m.ID)
	}
	if !slices.Equal(ids, []string{"alpha", "beta"}) {
		t.Fatalf("manifests %v, want alpha and beta", ids)
	}
}

func TestApplyFollowsDefaults(t *testing.T) {
	c, tools := catalog(t)
	if err := c.Apply(settings(nil)); err != nil {
		t.Fatal(err)
	}
	expectTools(t, tools, "beta.one", "core.keep")
}

func TestApplyEnablesAndDisables(t *testing.T) {
	c, tools := catalog(t)
	enabled := settings(map[string]ports.ModuleConfig{"alpha": {Enabled: true}, "beta": {Enabled: false}})
	if err := c.Apply(enabled); err != nil {
		t.Fatal(err)
	}
	expectTools(t, tools, "alpha.one", "alpha.two", "core.keep")

	disabled := settings(map[string]ports.ModuleConfig{"alpha": {Enabled: false}, "beta": {Enabled: true}})
	if err := c.Apply(disabled); err != nil {
		t.Fatal(err)
	}
	expectTools(t, tools, "beta.one", "core.keep")
}

func TestApplyIsIdempotent(t *testing.T) {
	c, tools := catalog(t)
	s := settings(map[string]ports.ModuleConfig{"alpha": {Enabled: true}})
	for range 3 {
		if err := c.Apply(s); err != nil {
			t.Fatalf("apply again: %v", err)
		}
	}
	expectTools(t, tools, "alpha.one", "alpha.two", "beta.one", "core.keep")
}

func TestApplyRestoresPartialRegistration(t *testing.T) {
	c, tools := catalog(t)
	s := settings(map[string]ports.ModuleConfig{"alpha": {Enabled: true}})
	if err := c.Apply(s); err != nil {
		t.Fatal(err)
	}
	// Someone else removed alpha's tools: the next apply puts them back.
	tools.UnregisterPrefix("alpha")
	if err := c.Apply(s); err != nil {
		t.Fatal(err)
	}
	expectTools(t, tools, "alpha.one", "alpha.two", "beta.one", "core.keep")
}

func TestApplyDisablesInvalidConfiguration(t *testing.T) {
	c, tools := catalog(t)
	if err := c.Apply(settings(map[string]ports.ModuleConfig{"alpha": {Enabled: true}})); err != nil {
		t.Fatal(err)
	}
	invalid := settings(map[string]ports.ModuleConfig{
		"alpha": {Enabled: true, Config: json.RawMessage(`{"limit":"many"}`)},
	})
	if err := c.Apply(invalid); err != nil {
		t.Fatal(err)
	}
	expectTools(t, tools, "beta.one", "core.keep")
}

func TestApplyReportsRegistrationFailure(t *testing.T) {
	tools := registry.New()
	c := builtin.New(tools, builtin.Module{Manifest: manifest("alpha", true), Commands: []*command.Command{nil}})
	if err := c.Apply(settings(nil)); err == nil {
		t.Fatal("a command not built by the core was registered")
	}
	expectTools(t, tools)
}

// A built-in module switched off, then on again, reads as an action again,
// even after an MCP server of the same name registered a lookalike (F1-8).
func TestApplyDeclaresAModuleEnabledAgain(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	one := commandtest.NewHandler("alpha.one")
	one.Activity = &command.Activity{}
	c := builtin.New(tools, builtin.Module{Manifest: manifest("alpha", false), Commands: []*command.Command{env.Wrap(t, one)}})
	if _, known := tools.Describe("alpha.one", nil); !known {
		t.Fatal("a module switched off is not declared")
	}
	if err := tools.Register(env.Wrap(t, commandtest.NewHandler("alpha.one"))); err != nil {
		t.Fatal(err)
	}
	if _, known := tools.Describe("alpha.one", nil); known {
		t.Fatal("an MCP lookalike reads as the built-in tool")
	}
	tools.UnregisterPrefix("alpha")
	if err := c.Apply(settings(map[string]ports.ModuleConfig{"alpha": {Enabled: true}})); err != nil {
		t.Fatal(err)
	}
	if _, known := tools.Describe("alpha.one", nil); !known {
		t.Error("the module enabled again does not read as an action")
	}
}
