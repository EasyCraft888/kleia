package main

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/agentfiles"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/contacts"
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
	modules, err := builtinModules(env.Core, tools, func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil, email.Deps{}, commandtest.NewHandler("knowledge.search"), cli.Deps{}, calendar.Deps{}, contacts.Deps{}, nil)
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

// The delegate's catalog reads the switches of the settings in force at
// each call, while the settings list every standard agent (E39-2); the
// user's agents follow the standard ones, switched alike (E39-3).
func TestAgentCatalogsFollowTheSettings(t *testing.T) {
	settings := ports.Settings{}
	users := agentfiles.New(t.TempDir(), subagent.Forbidden())
	standard, catalog, err := agentCatalogs(func() ports.Settings { return settings }, users)
	if err != nil {
		t.Fatal(err)
	}
	listed := func() []string {
		var out []string
		for _, p := range catalog.Agents() {
			out = append(out, p.Name)
		}
		return out
	}
	if got := listed(); !slices.Equal(got, []string{"research", "review", "summary"}) {
		t.Fatalf("never switched: %v", got)
	}
	settings.SubAgents.Agents = map[string]bool{"review": false}
	if got := listed(); !slices.Equal(got, []string{"research", "summary"}) {
		t.Fatalf("review off: %v", got)
	}
	if _, err := catalog.Agent("review"); err == nil {
		t.Fatal("review off was started")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SubagentAgentDisabled {
		t.Errorf("review off: %v", err)
	}
	if n := len(standard.Agents()); n != 3 {
		t.Errorf("the settings list %d standard agents", n)
	}
	digest := agentprofile.Profile{Name: "digest", Description: "Digests.", Prompt: "Go.", Tools: []string{"notes.read"}}
	if err := users.Create(context.Background(), digest); err != nil {
		t.Fatal(err)
	}
	if got := listed(); !slices.Equal(got, []string{"research", "summary", "digest"}) {
		t.Fatalf("with a user agent: %v", got)
	}
	settings.SubAgents.Agents = map[string]bool{"digest": false}
	if _, err := catalog.Agent("digest"); err == nil {
		t.Fatal("digest off was started")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SubagentAgentDisabled {
		t.Errorf("digest off: %v", err)
	}
}
