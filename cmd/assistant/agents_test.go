package main

import (
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// TestStandardAgentsUseRealTools: every tool of a standard agent is a tool
// of the assistant once every module is enabled (E39-1).
func TestStandardAgentsUseRealTools(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	modules, err := builtinModules(env.Core, tools, func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, email.Deps{}, commandtest.NewHandler("knowledge.search"), cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	all := ports.Settings{Modules: map[string]ports.ModuleConfig{}}
	for _, m := range modules.Manifests() {
		all.Modules[m.ID] = ports.ModuleConfig{Enabled: true, Config: json.RawMessage(`{}`)}
	}
	if err := modules.Apply(all); err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, name := range tools.Names() {
		known[name] = true
	}
	// The tools always registered, outside the switchable modules (the
	// user guide's left out: they need the guide to describe themselves).
	always := append(files.Handlers(files.Deps{}), notes.Handlers(notes.Deps{})...)
	always = append(always, scratchpad.Handlers(scratchpad.Deps{})...)
	always = append(always, todo.NewStore(todo.Deps{}).Handlers()...)
	for _, h := range always {
		known[h.Spec().Name] = true
	}
	catalog, err := subagent.Standard()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range catalog.Agents() {
		for _, tool := range p.Tools {
			if !known[tool] {
				t.Errorf("the standard agent %s lists %s, not a tool of the assistant", p.Name, tool)
			}
		}
	}
}
