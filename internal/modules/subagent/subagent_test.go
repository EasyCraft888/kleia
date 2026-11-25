package subagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/scratchpad"
	"github.com/easycraft/kleia/internal/modules/subagent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

var (
	remote = session.Model{Provider: "anthropic", Model: "claude"}
	local  = session.Model{Provider: "lmstudio", Model: "qwen"}
)

// models offers a remote and a local model, both served by llm; calls
// counts the LLM lookups, discovered the models asked about; discover, if
// set, runs at each Discover.
type models struct {
	llm        ports.LLM
	err        error
	calls      int
	discovered []session.Model
	discover   func()
}

func (m *models) Discover(_ context.Context, model session.Model) {
	m.discovered = append(m.discovered, model)
	if m.discover != nil {
		m.discover()
	}
}

func (m *models) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: remote}, {Model: local, Local: true}}
}

func (m *models) LLM(string, string) (ports.LLM, error) {
	m.calls++
	return m.llm, m.err
}

// pads is the conversation's scratchpad store.
type pads struct {
	mu  sync.Mutex
	set []string
}

func (p *pads) Scratchpad(context.Context, ports.ConversationID) (ports.Scratchpad, error) {
	return ports.Scratchpad{Content: "Parent plan"}, nil
}

func (p *pads) SetScratchpad(_ context.Context, _ ports.ConversationID, c string, at time.Time) (ports.Scratchpad, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.set = append(p.set, c)
	return ports.Scratchpad{Content: c, UpdatedAt: at}, nil
}

type world struct {
	env      *commandtest.Env
	delegate *command.Command
	models   *models
	pads     *pads
}

// newWorld registers notes.read, files.delete and the scratchpad tools, then
// the delegate tool on them, all automatic.
func newWorld(t *testing.T, llm ports.LLM, rules ...string) *world {
	t.Helper()
	return newPricedWorld(t, llm, nil, rules...)
}

// newPricedWorld is newWorld with the delegate's usage tracker.
func newPricedWorld(t *testing.T, llm ports.LLM, usage session.Usage, rules ...string) *world {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, append([]string{"*", "auto"}, rules...)...)
	reg := registry.New()
	p := &pads{}
	handlers := []command.Handler{commandtest.NewHandler("notes.read"), commandtest.NewHandler("files.delete")}
	handlers = append(handlers, scratchpad.Handlers(scratchpad.Deps{Store: p})...)
	for _, h := range handlers {
		if err := reg.Register(env.Wrap(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	m := &models{llm: llm}
	d := env.Wrap(t, subagent.New(reg, m, usage))
	if err := reg.Register(d); err != nil {
		t.Fatal(err)
	}
	return &world{env: env, delegate: d, models: m, pads: p}
}

var inv = command.Invocation{Conversation: "c", Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}}

func (w *world) run(ctx context.Context, args string) command.Result {
	res, _ := w.delegate.Execute(ctx, inv, json.RawMessage(args))
	return res
}

func on(model session.Model) context.Context {
	return session.WithModel(context.Background(), model)
}

func TestSpecAndDefaults(t *testing.T) {
	h := subagent.New(registry.New(), &models{}, nil)
	if s := h.Spec(); s.Name != "core.delegate" || s.Timeout != 10*time.Minute {
		t.Fatalf("spec %s, timeout %s", s.Name, s.Timeout)
	}
	if e := h.Effects(); e.Impact != command.ReadOnly || e.Output != command.Trusted || e.Source != "" {
		t.Fatalf("effects %+v", e)
	}
	if d := subagent.Defaults(); len(d) != 1 || d[0].Pattern != subagent.Name || d[0].Level != ports.LevelAuto {
		t.Fatalf("defaults %+v", d)
	}
}

func TestEmptyFinalTextFails(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("  ")))
	if res := w.run(on(remote), `{"name": "r", "task": "t", "tools": []}`); res.Status != command.StatusFailed {
		t.Fatalf("result %+v", res)
	}
}

func TestModelFailureFailsWithItsCode(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Fail(errors.New("overloaded"), false)))
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": []}`)
	if res.Status != command.StatusFailed || !strings.HasPrefix(res.Note, "model.failed") {
		t.Fatalf("result %+v", res)
	}
}

func TestUnservedModelFails(t *testing.T) {
	w := newWorld(t, llmtest.New())
	w.models.err = errors.New("no key")
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": []}`)
	if res.Status != command.StatusFailed || !strings.HasPrefix(res.Note, "model.not_configured") {
		t.Fatalf("result %+v", res)
	}
}

// A conversation whose model is no longer offered counts as local: it only
// delegates to a local model.
func TestUnlistedParentModelCountsAsLocal(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	gone := on(session.Model{Provider: "gone", Model: "x"})
	if res := w.run(gone, `{"name": "r", "task": "t", "tools": [], "model": "anthropic/claude"}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("to remote: %+v", res)
	}
	if len(llm.Requests()) != 0 || w.models.calls != 0 {
		t.Fatal("a model was called")
	}
	if res := w.run(gone, `{"name": "r", "task": "t", "tools": [], "model": "lmstudio/qwen"}`); res.Status != command.StatusSuccess {
		t.Fatalf("to local: %+v", res)
	}
}

// Without the conversation's model in the context, a delegation without a
// model fails closed: it never falls back to a default model.
func TestMissingConversationModelFails(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("done")))
	for _, args := range []string{
		`{"name": "r", "task": "t", "tools": []}`,
		`{"name": "r", "task": "t", "tools": [], "model": "lmstudio/qwen"}`,
	} {
		if res := w.run(context.Background(), args); res.Status != command.StatusFailed {
			t.Fatalf("%s: %+v", args, res)
		}
	}
	if w.models.calls != 0 {
		t.Fatal("a model was looked up")
	}
}

func TestUnknownModelListsTheOfferedOnes(t *testing.T) {
	w := newWorld(t, llmtest.New())
	res := w.run(on(remote), `{"name": "r", "task": "t", "tools": [], "model": "mistral/large"}`)
	if res.Status != command.StatusInvalidArgs ||
		!strings.Contains(res.Note, "anthropic/claude") || !strings.Contains(res.Note, "lmstudio/qwen") {
		t.Fatalf("result %+v", res)
	}
}

// A call outside an invocation (never through the core) fails closed.
func TestNoInvocationFails(t *testing.T) {
	h := subagent.New(registry.New(), &models{llm: llmtest.New(llmtest.Text("done"))}, nil)
	if _, err := h.Run(on(remote), json.RawMessage(`{"name": "r", "task": "t", "tools": []}`)); err == nil {
		t.Fatal("ran without an invocation")
	}
}

// A tool the sub-agent was not given is unknown to it, even one the agent
// has; it is never run.
func TestUndelegatedToolIsUnknown(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "files.delete", `{}`)), llmtest.Text("done"))
	w := newWorld(t, llm)
	if res := w.run(on(remote), `{"name": "r", "task": "t", "tools": ["notes.read"]}`); res.Status != command.StatusSuccess {
		t.Fatalf("result %+v", res)
	}
	last, _ := llm.LastRequest()
	result := last.Messages[len(last.Messages)-1].Parts[0].(ports.ToolResultPart)
	if !result.IsError || !strings.Contains(result.Content, "unknown") {
		t.Fatalf("result of files.delete: %+v", result)
	}
	for _, e := range w.env.Journal.Entries() {
		if e.Tool == "files.delete" {
			t.Fatal("files.delete ran")
		}
	}
}

// cancelOnCall cancels the delegation at the n-th model call.
type cancelOnCall struct {
	*llmtest.LLM
	n      int
	cancel context.CancelFunc
}

func (c *cancelOnCall) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	if len(c.Requests()) == c.n-1 {
		c.cancel()
	}
	return c.LLM.Complete(ctx, req) //nolint:wrapcheck // the double's own errors
}

// A cancelled delegation drops its scratchpad: the next sub-agent finds an
// empty one, and the conversation's is never written.
func TestCancelledDelegationDropsItsScratchpad(t *testing.T) {
	ctx, cancel := context.WithCancel(on(remote))
	llm := &cancelOnCall{LLM: llmtest.New(
		llmtest.Calls("", llmtest.Call("1", scratchpad.WriteName, `{"content": "Sub notes"}`)),
		llmtest.Hang(),
		llmtest.Calls("", llmtest.Call("2", scratchpad.ReadName, `{}`)),
		llmtest.Text("done"),
	), n: 2, cancel: cancel}
	w := newWorld(t, llm)
	args := `{"name": "r", "task": "t", "tools": ["scratchpad.read", "scratchpad.write"]}`
	if res := w.run(ctx, args); res.Status != command.StatusCancelled {
		t.Fatalf("first: %+v", res)
	}
	if res := w.run(on(remote), args); res.Status != command.StatusSuccess {
		t.Fatalf("second: %+v", res)
	}
	last, _ := llm.LastRequest()
	read := last.Messages[len(last.Messages)-1].Parts[0].(ports.ToolResultPart)
	if read.Content != "The scratchpad is empty." {
		t.Fatalf("the second sub-agent reads %q", read.Content)
	}
	if len(w.pads.set) != 0 {
		t.Fatalf("the conversation's scratchpad was written: %q", w.pads.set)
	}
}

// The sub-agent's model is discovered before it is called: a model that
// turns out to take no tools is offered none.
func TestModelIsDiscoveredBeforeTheCall(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	w.models.discover = func() { llm.WithCapabilities(ports.Capabilities{ContextWindow: 8000}) }
	if res := w.run(on(remote), `{"name": "r", "task": "t", "tools": ["notes.read"], "model": "lmstudio/qwen"}`); res.Status != command.StatusSuccess {
		t.Fatalf("result %+v", res)
	}
	if len(w.models.discovered) != 1 || w.models.discovered[0] != local {
		t.Fatalf("discovered %+v, want %+v", w.models.discovered, local)
	}
	if req, _ := llm.LastRequest(); len(req.Tools) != 0 {
		t.Fatalf("a model without tools is offered %d", len(req.Tools))
	}
}

// Set to confirm, an invalid delegation is refused before the user is
// asked; a valid one asks.
func TestInvalidDelegationRefusedBeforeApproval(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("done")), subagent.Name, "confirm")
	for _, args := range []string{
		`{"name": "r", "task": "  ", "tools": []}`,
		`{"name": "r", "task": "t", "tools": ["files.move"]}`,
		`{"name": "r", "task": "t", "tools": ["core.delegate"]}`,
		`{"name": "r", "task": "t", "tools": [], "model": "mistral/large"}`,
	} {
		if res := w.run(on(local), args); res.Status != command.StatusInvalidArgs {
			t.Fatalf("%s: %+v", args, res)
		}
	}
	if res := w.run(on(local), `{"name": "r", "task": "t", "tools": [], "model": "anthropic/claude"}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("local to remote: %+v", res)
	}
	if n := len(w.env.Approver.Requests()); n != 0 {
		t.Fatalf("the user was asked %d times", n)
	}
	w.run(on(local), `{"name": "r", "task": "t", "tools": []}`)
	if n := len(w.env.Approver.Requests()); n != 1 {
		t.Fatalf("a valid delegation asked %d times", n)
	}
}
