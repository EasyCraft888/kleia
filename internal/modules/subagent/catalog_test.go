package subagent_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// The standard catalog holds research, review and summary, each valid.
func TestStandardCatalog(t *testing.T) {
	c, err := subagent.Standard()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range c.Agents() {
		names = append(names, p.Name)
		if err := agentprofile.Validate(p, nil, nil); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
	}
	if !slices.Equal(names, []string{"research", "review", "summary"}) {
		t.Errorf("standard agents %v", names)
	}
	if p, err := c.Agent("review"); err != nil || p.Name != "review" {
		t.Errorf("Agent(review) = %+v, %v", p, err)
	}
	if _, err := c.Agent("nobody"); !hasCode(err, errcode.SubagentUnknownAgent) {
		t.Errorf("an agent outside the catalog: %v", err)
	}
}

func reader(tools ...string) agentprofile.Profile {
	return agentprofile.Profile{Name: "reader", Description: "Reads the notes.", Prompt: "Be brief.", Tools: tools}
}

// A catalog refuses a tool a sub-agent never gets, and a name twice; a
// tool the assistant lacks is checked only at the delegation.
func TestNewCatalogRefusals(t *testing.T) {
	if _, err := subagent.NewCatalog(reader("notes.read", "core.delegate")); err == nil {
		t.Fatal("a profile with core.delegate was accepted")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.AgentProfileForbiddenTool {
		t.Errorf("forbidden tool: %v", err)
	}
	if _, err := subagent.NewCatalog(reader("notes.read"), reader("files.read")); err == nil {
		t.Error("two agents of the same name were accepted")
	}
	if _, err := subagent.NewCatalog(reader("no.such_tool")); err != nil {
		t.Errorf("a tool missing now: %v", err)
	}
}

// catalogOf is a catalog of the profiles, valid.
func catalogOf(t *testing.T, profiles ...agentprofile.Profile) subagent.Catalog {
	t.Helper()
	c, err := subagent.NewCatalog(profiles...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The delegate's description lists the agents that can start: an agent
// with none of its tools left is not; no catalog, no section.
func TestDescriptionListsTheAgentsThatCanStart(t *testing.T) {
	if d := subagent.New(registry.New(), &models{}, nil, nil, nil, nil).Spec().Description; strings.Contains(d, "Agents you can start") {
		t.Errorf("no catalog: %q", d)
	}
	archivist := agentprofile.Profile{Name: "archivist", Description: "Files documents.", Prompt: "File.", Tools: []string{"files.archive"}}
	w := newCatalogWorld(t, llmtest.New(), nil, catalogOf(t, reader("notes.read", "files.archive"), archivist))
	d := w.handler.Spec().Description
	if !strings.Contains(d, "\n- reader: Reads the notes.") || strings.Contains(d, "archivist") {
		t.Errorf("description %q", d)
	}
	only := newCatalogWorld(t, llmtest.New(), nil, catalogOf(t, archivist))
	if d := only.handler.Spec().Description; strings.Contains(d, "Agents you can start") {
		t.Errorf("no agent can start: %q", d)
	}
}

// An agent of the catalog works under System then its prompt, with its
// tools the assistant has, and its delegate call names it.
func TestDelegationToAnAgent(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newCatalogWorld(t, llm, nil, catalogOf(t, reader("notes.read", "files.archive")))
	s := newScope()
	ctx := in(s, remote)
	d := w.run(ctx, `{"name": "r", "task": "t", "agent": "reader"}`)
	if d.Status != command.StatusSuccess ||
		string(d.Output.Data) != `{"name":"r","state":"running","model":"anthropic/claude","agent":"reader"}` {
		t.Fatalf("delegate %+v", d)
	}
	if res := w.waitFor(ctx, `{}`); res.Output.Text != "r (done)\ndone" {
		t.Fatalf("wait %+v", res)
	}
	late := s.close()
	if string(late["d1"].Data) != `{"name":"r","state":"done","model":"anthropic/claude","agent":"reader"}` {
		t.Errorf("late data %s", late["d1"].Data)
	}
	req, ok := llm.LastRequest()
	if !ok || req.System != subagent.System+"\n\nBe brief." {
		t.Fatalf("system %q", req.System)
	}
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "notes.read") || slices.Contains(names, "files.delete") || slices.Contains(names, "files.archive") {
		t.Errorf("offered %v", names)
	}
}

// The model: the named one wins, then the agent's when offered and
// allowed, then the conversation's.
func TestAgentModel(t *testing.T) {
	withModel := func(model string) subagent.Catalog {
		p := reader("notes.read")
		p.Model = model
		return catalogOf(t, p)
	}
	cases := []struct {
		name, model, args string
		parent, want      string
	}{
		{"the agent's", "lmstudio/qwen", `{"name": "r", "task": "t", "agent": "reader"}`, "remote", "lmstudio/qwen"},
		{"named wins", "lmstudio/qwen", `{"name": "r", "task": "t", "agent": "reader", "model": "anthropic/claude"}`, "remote", "anthropic/claude"},
		{"not offered", "mistral/large", `{"name": "r", "task": "t", "agent": "reader"}`, "remote", "anthropic/claude"},
		{"remote from local", "anthropic/claude", `{"name": "r", "task": "t", "agent": "reader"}`, "local", "lmstudio/qwen"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newCatalogWorld(t, llmtest.New(llmtest.Text("done")), nil, withModel(c.model))
			parent := remote
			if c.parent == "local" {
				parent = local
			}
			d, _ := w.delegateAndWait(t, parent, c.args)
			var data struct{ Model string }
			if err := json.Unmarshal(d.Output.Data, &data); err != nil || data.Model != c.want {
				t.Errorf("delegate %+v, want %s", d, c.want)
			}
		})
	}
}

// A delegation to an agent outside the catalog, with none of its tools
// left, or given tools as well, is refused before any model is called.
func TestAgentRefusals(t *testing.T) {
	cases := []struct {
		name, args string
		catalog    bool
		status     command.Status
		code       string
	}{
		{"no catalog", `{"name": "r", "task": "t", "agent": "reader"}`, false, command.StatusFailed, "subagent.unknown_agent agent=reader"},
		{"unknown agent", `{"name": "r", "task": "t", "agent": "clerk"}`, true, command.StatusFailed, "subagent.unknown_agent agent=clerk"},
		{"no tool left", `{"name": "r", "task": "t", "agent": "archivist"}`, true, command.StatusFailed, "subagent.agent_unavailable agent=archivist"},
		{"tools as well", `{"name": "r", "task": "t", "agent": "reader", "tools": []}`, true, command.StatusInvalidArgs, ""},
		{"neither agent nor tools", `{"name": "r", "task": "t"}`, true, command.StatusInvalidArgs, ""},
	}
	archivist := agentprofile.Profile{Name: "archivist", Description: "Files documents.", Prompt: "File.", Tools: []string{"files.archive"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var catalog subagent.Catalog
			if c.catalog {
				catalog = catalogOf(t, reader("notes.read"), archivist)
			}
			llm := llmtest.New(llmtest.Text("done"))
			w := newCatalogWorld(t, llm, nil, catalog)
			d, _ := w.delegateAndWait(t, remote, c.args)
			if d.Status != c.status || !strings.Contains(d.Note, c.code) {
				t.Errorf("result %+v", d)
			}
			if len(llm.Requests()) != 0 || w.models.calls != 0 {
				t.Error("a model was called")
			}
		})
	}
}

// hasCode reports whether err carries that code.
func hasCode(err error, code errcode.Code) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}

// The user's switches, read at each call: an agent turned off is no longer
// listed and is refused as disabled, an unknown one stays unknown, a switch
// outside the catalog changes nothing; no switches, every agent is on.
func TestSwitchedCatalog(t *testing.T) {
	archivist := agentprofile.Profile{Name: "archivist", Description: "Files documents.", Prompt: "File.", Tools: []string{"files.archive"}}
	base := catalogOf(t, reader("notes.read"), archivist)
	if all := subagent.Switched(base, nil).Agents(); len(all) != 2 {
		t.Fatalf("no switches: %v", all)
	}
	switches := map[string]bool{"translator": false, "reader": true}
	c := subagent.Switched(base, func() map[string]bool { return switches })
	names := func() []string {
		var out []string
		for _, p := range c.Agents() {
			out = append(out, p.Name)
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"reader", "archivist"}) {
		t.Fatalf("all on: %v", got)
	}
	switches = map[string]bool{"archivist": false}
	if got := names(); !slices.Equal(got, []string{"reader"}) {
		t.Fatalf("archivist off: %v", got)
	}
	if _, err := c.Agent("archivist"); !hasCode(err, errcode.SubagentAgentDisabled) {
		t.Errorf("Agent(archivist) off: %v", err)
	}
	if p, err := c.Agent("reader"); err != nil || p.Name != "reader" {
		t.Errorf("Agent(reader) = %+v, %v", p, err)
	}
	if _, err := c.Agent("clerk"); !hasCode(err, errcode.SubagentUnknownAgent) {
		t.Errorf("Agent(clerk): %v", err)
	}
}

// A delegation to an agent turned off is refused before the user is asked;
// one turned off while the user approves it is refused again when it runs,
// before any model is called.
func TestDisabledAgentRefusedInPrepareAndRun(t *testing.T) {
	var mu sync.Mutex
	switches := map[string]bool{}
	set := func(on bool) {
		mu.Lock()
		defer mu.Unlock()
		switches = map[string]bool{"reader": on}
	}
	catalog := subagent.Switched(catalogOf(t, reader("notes.read")), func() map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		return switches
	})
	llm := llmtest.New(llmtest.Text("done"))
	w := newCatalogWorld(t, llm, nil, catalog, subagent.Name, "confirm")
	s := newScope()
	defer s.close()
	ctx := in(s, remote)
	args := `{"name": "r", "task": "t", "agent": "reader"}`

	set(false)
	if d := w.run(ctx, args); d.Status != command.StatusFailed || !strings.Contains(d.Note, "subagent.agent_disabled agent=reader") {
		t.Fatalf("turned off before: %+v", d)
	}
	if n := len(w.env.Approver.Requests()); n != 0 {
		t.Fatalf("the user was asked %d times", n)
	}

	set(true)
	w.env.Approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		set(false)
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
	}
	if d := w.run(ctx, args); d.Status != command.StatusFailed || !strings.Contains(d.Note, "subagent.agent_disabled agent=reader") {
		t.Fatalf("turned off during the approval: %+v", d)
	}
	if n := len(w.env.Approver.Requests()); n != 1 {
		t.Fatalf("the user was asked %d times", n)
	}
	if len(llm.Requests()) != 0 || w.models.calls != 0 {
		t.Error("a model was called")
	}
}

// fakeUsers is a user's agents folder, read at each call.
type fakeUsers struct {
	entries []ports.AgentEntry
	err     error
	reads   int
}

func (f *fakeUsers) List(context.Context) ([]ports.AgentEntry, error) {
	f.reads++
	return f.entries, f.err
}

func names(ps []agentprofile.Profile) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Name)
	}
	return out
}

// The user's valid agents follow the standard ones, read again at each
// call; a file in error or named as a standard agent is never offered.
func TestWithUserAgents(t *testing.T) {
	standard, err := subagent.Standard()
	if err != nil {
		t.Fatal(err)
	}
	digest := agentprofile.Profile{Name: "digest", Description: "Digests.", Prompt: "Go.", Tools: []string{"notes.read"}}
	shadow := agentprofile.Profile{Name: "research", Description: "Mine.", Prompt: "Go.", Tools: []string{"notes.read"}}
	users := &fakeUsers{entries: []ports.AgentEntry{
		{Name: "broken", Err: errcode.New(errcode.AgentProfileMissingDescription)},
		{Name: "digest", Profile: digest},
		{Name: "research", Profile: shadow},
	}}
	c := subagent.WithUserAgents(standard, users)
	if got := names(c.Agents()); !slices.Equal(got, []string{"research", "review", "summary", "digest"}) {
		t.Errorf("listed %v", got)
	}
	if p, err := c.Agent("digest"); err != nil || p.Description != "Digests." {
		t.Errorf("Agent(digest) = %+v, %v", p, err)
	}
	if p, err := c.Agent("research"); err != nil || p.Description == "Mine." {
		t.Errorf("Agent(research) = %+v, %v: the standard one wins", p, err)
	}
	for _, name := range []string{"broken", "nobody"} {
		if _, err := c.Agent(name); !hasCode(err, errcode.SubagentUnknownAgent) {
			t.Errorf("Agent(%s): %v", name, err)
		}
	}
	users.entries = users.entries[:1]
	if got := names(c.Agents()); !slices.Equal(got, []string{"research", "review", "summary"}) {
		t.Errorf("once digest is gone: %v", got)
	}
	users.err = errcode.New(errcode.Internal)
	if got := names(c.Agents()); len(got) != 3 {
		t.Errorf("a folder that cannot be read: %v", got)
	}
}

// A user agent turned off is refused at the delegation like a standard
// one (E39-2 switches over E39-3 agents).
func TestUserAgentTurnedOff(t *testing.T) {
	standard, err := subagent.Standard()
	if err != nil {
		t.Fatal(err)
	}
	digest := agentprofile.Profile{Name: "digest", Description: "Digests.", Prompt: "Go.", Tools: []string{"notes.read"}}
	c := subagent.Switched(subagent.WithUserAgents(standard, &fakeUsers{entries: []ports.AgentEntry{{Name: "digest", Profile: digest}}}),
		func() map[string]bool { return map[string]bool{"digest": false} })
	if _, err := c.Agent("digest"); !hasCode(err, errcode.SubagentAgentDisabled) {
		t.Errorf("digest turned off: %v", err)
	}
	if got := names(c.Agents()); slices.Contains(got, "digest") {
		t.Errorf("digest turned off is listed: %v", got)
	}
	if !slices.Contains(subagent.Forbidden(), "memory.save") {
		t.Errorf("forbidden %v", subagent.Forbidden())
	}
}
