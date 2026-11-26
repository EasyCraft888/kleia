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
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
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
	mu         sync.Mutex
	calls      int
	discovered []session.Model
	discover   func()
}

func (m *models) Discover(_ context.Context, model session.Model) {
	m.mu.Lock()
	m.discovered = append(m.discovered, model)
	m.mu.Unlock()
	if m.discover != nil {
		m.discover()
	}
}

func (m *models) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: remote}, {Model: local, Local: true}}
}

func (m *models) LLM(string, string) (ports.LLM, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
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

// scope is the scope of one message, as the session opens it.
type scope struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
	late   map[string]ports.LateResult
}

func newScope() *scope {
	s := &scope{late: map[string]ports.LateResult{}}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

func (s *scope) Go(ctx context.Context, callID string, f func(context.Context) ports.LateResult) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(s.ctx, cancel)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer stop()
		r := f(fctx)
		s.mu.Lock()
		s.late[callID] = r
		s.mu.Unlock()
	}()
	return true
}

// close ends the message: what still works is stopped.
func (s *scope) close() map[string]ports.LateResult {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
	return s.late
}

// sink keeps the ends of the sub-agents.
type sink struct {
	mu     sync.Mutex
	ends   []agent.SubAgentEnded
	events []agent.Event
}

func (k *sink) receive(_ ports.ConversationID, e agent.Event) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.events = append(k.events, e)
	if end, ok := e.(agent.SubAgentEnded); ok {
		k.ends = append(k.ends, end)
	}
}

func (k *sink) eventsCopy() []agent.Event {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]agent.Event(nil), k.events...)
}

func (k *sink) all() []agent.SubAgentEnded {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]agent.SubAgentEnded(nil), k.ends...)
}

type world struct {
	env      *commandtest.Env
	handler  *subagent.Handler
	delegate *command.Command
	wait     *command.Command
	stop     *command.Command
	models   *models
	pads     *pads
	sink     *sink
	limit    int
	calls    int
}

// newWorld registers notes.read, files.delete and the scratchpad tools, then
// the sub-agent tools on them, all automatic unless rules say otherwise.
func newWorld(t *testing.T, llm ports.LLM, rules ...string) *world {
	t.Helper()
	return newPricedWorld(t, llm, nil, rules...)
}

// newPricedWorld is newWorld with the sub-agents' usage tracker.
func newPricedWorld(t *testing.T, llm ports.LLM, usage session.Usage, rules ...string) *world {
	t.Helper()
	return newCatalogWorld(t, llm, usage, nil, rules...)
}

// newCatalogWorld is newPricedWorld with the catalog of agents.
func newCatalogWorld(t *testing.T, llm ports.LLM, usage session.Usage, catalog subagent.Catalog, rules ...string) *world {
	t.Helper()
	return newCoreWorld(t, command.Deps{}, llm, usage, catalog, rules...)
}

// newCoreWorld is newCatalogWorld on a core of deps.
func newCoreWorld(t *testing.T, deps command.Deps, llm ports.LLM, usage session.Usage, catalog subagent.Catalog, rules ...string) *world {
	t.Helper()
	env := commandtest.NewEnv(t, deps, append([]string{"*", "auto"}, rules...)...)
	reg := registry.New()
	p := &pads{}
	handlers := []command.Handler{commandtest.NewHandler("notes.read"), commandtest.NewHandler("files.delete")}
	handlers = append(handlers, scratchpad.Handlers(scratchpad.Deps{Store: p})...)
	for _, h := range handlers {
		if err := reg.Register(env.Wrap(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	w := &world{env: env, models: &models{llm: llm}, pads: p, sink: &sink{}}
	w.handler = subagent.New(reg, w.models, usage, w.sink.receive, func() int { return w.limit }, catalog)
	tools := w.handler.Handlers()
	cmds := make([]*command.Command, len(tools))
	for i, h := range tools {
		cmds[i] = env.Wrap(t, h)
		if err := reg.Register(cmds[i]); err != nil {
			t.Fatal(err)
		}
	}
	w.delegate, w.wait, w.stop = cmds[0], cmds[1], cmds[2]
	return w
}

func invocation(conv ports.ConversationID, callID string) command.Invocation {
	return command.Invocation{Conversation: conv, Chain: []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}, CallID: callID}
}

// in is a message on a model, in its scope.
func in(s *scope, model session.Model) context.Context {
	return ports.WithTurnScope(session.WithModel(context.Background(), model), s)
}

// run delegates on the conversation "c".
func (w *world) run(ctx context.Context, args string) command.Result {
	return w.runOn(ctx, "c", args)
}

func (w *world) runOn(ctx context.Context, conv ports.ConversationID, args string) command.Result {
	w.calls++
	res, _ := w.delegate.Execute(ctx, invocation(conv, "d"+string(rune('0'+w.calls))), json.RawMessage(args))
	return res
}

func (w *world) waitFor(ctx context.Context, args string) command.Result {
	return w.waitOn(ctx, "c", args)
}

func (w *world) waitOn(ctx context.Context, conv ports.ConversationID, args string) command.Result {
	res, _ := w.wait.Execute(ctx, invocation(conv, "w"), json.RawMessage(args))
	return res
}

func (w *world) stopNamed(ctx context.Context, name string) command.Result {
	res, _ := w.stop.Execute(ctx, invocation("c", "s"), json.RawMessage(`{"name": "`+name+`"}`))
	return res
}

// delegateAndWait delegates in a message of its own, waits for the
// sub-agent and closes the message.
func (w *world) delegateAndWait(t *testing.T, model session.Model, args string) (command.Result, command.Result) {
	t.Helper()
	s := newScope()
	ctx := in(s, model)
	d := w.run(ctx, args)
	var res command.Result
	if d.Status == command.StatusSuccess {
		res = w.waitFor(ctx, `{}`)
	}
	s.close()
	return d, res
}

func TestSpecAndDefaults(t *testing.T) {
	h := subagent.New(registry.New(), &models{}, nil, nil, nil, nil)
	tools := h.Handlers()
	if len(tools) != 3 {
		t.Fatalf("%d tools", len(tools))
	}
	want := []struct {
		name    string
		timeout time.Duration
	}{{"core.delegate", 0}, {"core.subagent_wait", 10*time.Minute + 30*time.Second}, {"core.subagent_stop", 0}}
	for i, tool := range tools {
		if s := tool.Spec(); s.Name != want[i].name || s.Timeout != want[i].timeout {
			t.Fatalf("spec %s, timeout %s", s.Name, s.Timeout)
		}
		if e := tool.Effects(); e.Impact != command.ReadOnly || e.Output != command.Trusted || e.Source != "" {
			t.Fatalf("%s: effects %+v", want[i].name, e)
		}
	}
	d := subagent.Defaults()
	if len(d) != 3 {
		t.Fatalf("defaults %+v", d)
	}
	for i, r := range d {
		if r.Pattern != want[i].name || r.Level != ports.LevelAuto {
			t.Fatalf("defaults %+v", d)
		}
	}
	if !strings.Contains(tools[0].Spec().Description, "memory.save") {
		t.Fatal("the delegate's description says nothing of the memories")
	}
}

// A delegation returns at once; the wait returns the answer, and the
// delegate call gets the sub-agent's final state once the message ends.
func TestDelegationReturnsAtOnceAndTheWaitReadsTheAnswer(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("A and B agree.")))
	s := newScope()
	ctx := in(s, remote)
	d := w.run(ctx, `{"name": "research", "task": "t", "tools": ["notes.read"]}`)
	if d.Status != command.StatusSuccess || d.Output.Text != "sub-agent research started" ||
		string(d.Output.Data) != `{"name":"research","state":"running","model":"anthropic/claude"}` || d.Untrusted {
		t.Fatalf("delegate %+v", d)
	}
	res := w.waitFor(ctx, `{}`)
	if res.Status != command.StatusSuccess || res.Output.Text != "research (done)\nA and B agree." || res.Untrusted {
		t.Fatalf("wait %+v", res)
	}
	if string(res.Output.Data) != `{"subagents":[{"name":"research","callId":"d1","state":"done"}]}` {
		t.Fatalf("wait data %s", res.Output.Data)
	}
	// Read: the next wait has nothing left.
	if again := w.waitFor(ctx, `{}`); again.Output.Text != "No sub-agent to wait for." {
		t.Fatalf("second wait %+v", again)
	}
	late := s.close()
	if string(late["d1"].Data) != `{"name":"research","state":"done","model":"anthropic/claude"}` {
		t.Fatalf("late %+v", late)
	}
	ends := w.sink.all()
	if len(ends) != 1 || ends[0].CallID != "d1" || ends[0].Name != "research" || ends[0].Status != command.StatusSuccess ||
		ends[0].Result != "A and B agree." || ends[0].Code != "" {
		t.Fatalf("ends %+v", ends)
	}
	// Every inner call carries the delegate call.
	for _, e := range w.env.Journal.Entries() {
		if e.Tool == "notes.read" && len(e.Chain) != 2 {
			t.Fatalf("chain %+v", e.Chain)
		}
	}
}

// An inner call asking for a validation carries the delegate call's id,
// never the sub-agent's own call.
func TestInnerApprovalCarriesTheDelegateCall(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Calls("", llmtest.Call("inner", "notes.read", `{}`)), llmtest.Text("done")), "notes.read", "confirm")
	if _, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["notes.read"]}`); res.Status != command.StatusSuccess {
		t.Fatalf("wait %+v", res)
	}
	reqs := w.env.Approver.Requests()
	if len(reqs) != 1 || reqs[0].CallID != "d1" || reqs[0].Tool != "notes.read" {
		t.Fatalf("requests %+v", reqs)
	}
}

// A sub-agent never gets a tool forbidden in the conversation it works for,
// and each of its calls runs under that conversation's rules (ADR 0069).
func TestASubAgentGetsNoToolForbiddenInItsConversation(t *testing.T) {
	perms := &commandtest.Permissions{}
	perms.Set("c", commandtest.Rules("*", "auto", "files.delete", "forbidden")...)
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "notes.read", `{}`)), llmtest.Text("done"))
	w := newCoreWorld(t, command.Deps{Permissions: perms}, llm, nil, nil)
	d, _ := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["files.delete"]}`)
	if d.Status != command.StatusInvalidArgs || !strings.Contains(d.Note, "files.delete is not one of your tools") {
		t.Fatalf("delegate %+v", d)
	}
	d, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["notes.read"]}`)
	if d.Status != command.StatusSuccess || res.Status != command.StatusSuccess {
		t.Fatalf("delegate %+v, wait %+v", d, res)
	}
	for _, e := range w.env.Journal.Entries() {
		if e.Tool == "notes.read" && e.Conversation != "c" {
			t.Fatalf("inner call on %q", e.Conversation)
		}
	}
	if req, _ := llm.LastRequest(); len(req.Tools) != 1 || req.Tools[0].Name != "notes.read" {
		t.Fatalf("sub-agent offered %+v", req.Tools)
	}
}

func TestEmptyFinalTextFails(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("  ")))
	if _, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": []}`); res.Output.Text != "r (failed: tool.failed)" {
		t.Fatalf("wait %+v", res)
	}
}

func TestModelFailureFailsWithItsCode(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Fail(errors.New("overloaded"), false)))
	_, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": []}`)
	if res.Output.Text != "r (failed: model.failed)" {
		t.Fatalf("wait %+v", res)
	}
	if ends := w.sink.all(); len(ends) != 1 || ends[0].Status != command.StatusFailed || ends[0].Code != errcode.ModelFailed {
		t.Fatalf("ends %+v", ends)
	}
}

func TestUnservedModelFails(t *testing.T) {
	w := newWorld(t, llmtest.New())
	w.models.err = errors.New("no key")
	d, _ := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": []}`)
	if d.Status != command.StatusFailed || !strings.HasPrefix(d.Note, "model.not_configured") {
		t.Fatalf("result %+v", d)
	}
}

// A conversation whose model is no longer offered counts as local: it only
// delegates to a local model.
func TestUnlistedParentModelCountsAsLocal(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	gone := session.Model{Provider: "gone", Model: "x"}
	if d, _ := w.delegateAndWait(t, gone, `{"name": "r", "task": "t", "tools": [], "model": "anthropic/claude"}`); d.Status != command.StatusInvalidArgs {
		t.Fatalf("to remote: %+v", d)
	}
	if len(llm.Requests()) != 0 || w.models.calls != 0 {
		t.Fatal("a model was called")
	}
	if _, res := w.delegateAndWait(t, gone, `{"name": "r", "task": "t", "tools": [], "model": "lmstudio/qwen"}`); res.Output.Text != "r (done)\ndone" {
		t.Fatalf("to local: %+v", res)
	}
}

// Without the conversation's model in the context, a delegation without a
// model fails closed: it never falls back to a default model.
func TestMissingConversationModelFails(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("done")))
	ctx := ports.WithTurnScope(context.Background(), newScope())
	for _, args := range []string{
		`{"name": "r", "task": "t", "tools": []}`,
		`{"name": "r", "task": "t", "tools": [], "model": "lmstudio/qwen"}`,
	} {
		if res := w.run(ctx, args); res.Status != command.StatusFailed {
			t.Fatalf("%s: %+v", args, res)
		}
	}
	if w.models.calls != 0 {
		t.Fatal("a model was looked up")
	}
}

func TestUnknownModelListsTheOfferedOnes(t *testing.T) {
	w := newWorld(t, llmtest.New())
	d, _ := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": [], "model": "mistral/large"}`)
	if d.Status != command.StatusInvalidArgs ||
		!strings.Contains(d.Note, "anthropic/claude") || !strings.Contains(d.Note, "lmstudio/qwen") {
		t.Fatalf("result %+v", d)
	}
}

// A call outside an invocation (never through the core), or outside a
// message, fails closed.
func TestNoInvocationOrScopeFails(t *testing.T) {
	h := subagent.New(registry.New(), &models{llm: llmtest.New(llmtest.Text("done"))}, nil, nil, nil, nil)
	if _, err := h.Run(in(newScope(), remote), json.RawMessage(`{"name": "r", "task": "t", "tools": []}`)); err == nil {
		t.Fatal("ran without an invocation")
	}
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	if res := w.run(session.WithModel(context.Background(), remote), `{"name": "r", "task": "t", "tools": []}`); res.Status != command.StatusFailed {
		t.Fatalf("ran without a message: %+v", res)
	}
	if len(llm.Requests()) != 0 {
		t.Fatal("a model was called")
	}
	for _, tool := range w.handler.Handlers()[1:] {
		if _, err := tool.Run(context.Background(), json.RawMessage(`{"name": "r"}`)); err == nil {
			t.Fatalf("%s ran without an invocation", tool.Spec().Name)
		}
	}
}

// A tool the sub-agent was not given is unknown to it, even one the agent
// has; it is never run.
func TestUndelegatedToolIsUnknown(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "files.delete", `{}`)), llmtest.Text("done"))
	w := newWorld(t, llm)
	if _, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["notes.read"]}`); res.Output.Text != "r (done)\ndone" {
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

// waitHanging waits until the sub-agent hangs on its n-th model call.
func waitHanging(t *testing.T, llm *llmtest.LLM, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(llm.Requests()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("the sub-agent made %d model calls, expected %d", len(llm.Requests()), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// A stopped sub-agent drops its scratchpad: the next sub-agent finds an
// empty one, and the conversation's is never written.
func TestStoppedSubAgentDropsItsScratchpad(t *testing.T) {
	llm := llmtest.New(
		llmtest.Calls("", llmtest.Call("1", scratchpad.WriteName, `{"content": "Sub notes"}`)),
		llmtest.Hang(),
		llmtest.Calls("", llmtest.Call("2", scratchpad.ReadName, `{}`)),
		llmtest.Text("done"),
	)
	w := newWorld(t, llm)
	s := newScope()
	ctx := in(s, remote)
	args := `{"name": "r", "task": "t", "tools": ["scratchpad.read", "scratchpad.write"]}`
	if d := w.run(ctx, args); d.Status != command.StatusSuccess {
		t.Fatalf("first: %+v", d)
	}
	waitHanging(t, llm, 2)
	if res := w.stopNamed(ctx, "r"); res.Status != command.StatusSuccess || res.Output.Text != "stopped" {
		t.Fatalf("stop %+v", res)
	}
	if res := w.waitFor(ctx, `{"names": ["r"]}`); res.Output.Text != "r (stopped: subagent.stopped)" {
		t.Fatalf("wait %+v", res)
	}
	// Read and ended: the name is free again in the same message.
	if d := w.run(ctx, args); d.Status != command.StatusSuccess {
		t.Fatalf("second: %+v", d)
	}
	if res := w.waitFor(ctx, `{}`); res.Output.Text != "r (done)\ndone" {
		t.Fatalf("second wait %+v", res)
	}
	s.close()
	last, _ := llm.LastRequest()
	read := last.Messages[len(last.Messages)-1].Parts[0].(ports.ToolResultPart)
	if read.Content != "The scratchpad is empty." {
		t.Fatalf("the second sub-agent reads %q", read.Content)
	}
	if len(w.pads.set) != 0 {
		t.Fatalf("the conversation's scratchpad was written: %q", w.pads.set)
	}
}

// A sub-agent still working when the message ends is stopped, its state
// left on its delegate call.
func TestMessageEndStopsWhatStillWorks(t *testing.T) {
	llm := llmtest.New(llmtest.Hang())
	w := newWorld(t, llm)
	s := newScope()
	if d := w.run(in(s, remote), `{"name": "r", "task": "t", "tools": []}`); d.Status != command.StatusSuccess {
		t.Fatalf("delegate %+v", d)
	}
	waitHanging(t, llm, 1)
	late := s.close()
	if string(late["d1"].Data) != `{"name":"r","state":"stopped","code":"subagent.stopped_answer_ended","model":"anthropic/claude"}` {
		t.Fatalf("late %+v", late)
	}
	if ends := w.sink.all(); len(ends) != 1 || ends[0].Status != command.StatusCancelled || ends[0].Code != errcode.SubagentStoppedAnswerEnded {
		t.Fatalf("ends %+v", ends)
	}
	// Gone with the message: the name is free, the stop knows it no more.
	if w.handler.Cancel("c", "d1") {
		t.Fatal("cancelled a sub-agent of an ended message")
	}
}

// A sub-agent over its lifetime is stopped with the timeout's code.
func TestLifetimeTimeoutStopsTheSubAgent(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Hang()))
	subagent.SetLifetime(w.handler, 20*time.Millisecond)
	_, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": []}`)
	if res.Output.Text != "r (stopped: tool.timeout)" {
		t.Fatalf("wait %+v", res)
	}
	if ends := w.sink.all(); len(ends) != 1 || ends[0].Status != command.StatusTimeout || ends[0].Code != errcode.ToolTimeout {
		t.Fatalf("ends %+v", ends)
	}
}

// Stopping a sub-agent that already ended says so and changes nothing.
func TestStopOnAnEndedSubAgent(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("done")))
	s := newScope()
	ctx := in(s, remote)
	w.run(ctx, `{"name": "r", "task": "t", "tools": []}`)
	if res := w.waitFor(ctx, `{"names": ["r"]}`); res.Output.Text != "r (done)\ndone" {
		t.Fatalf("wait %+v", res)
	}
	if res := w.stopNamed(ctx, "r"); res.Status != command.StatusSuccess || res.Output.Text != "already ended: done" {
		t.Fatalf("stop %+v", res)
	}
	if w.handler.Cancel("c", "d1") {
		t.Fatal("Cancel cancelled an ended sub-agent")
	}
	if res := w.stopNamed(ctx, "nobody"); res.Status != command.StatusInvalidArgs {
		t.Fatalf("stop of an unknown one %+v", res)
	}
	s.close()
}

// Handler.Cancel cancels a working sub-agent by its delegate call, without
// waiting for it; the wait reports the user's cancel. An unknown call, or
// another conversation's, cancels nothing.
func TestHandlerCancel(t *testing.T) {
	llm := llmtest.New(llmtest.Hang())
	w := newWorld(t, llm)
	s := newScope()
	ctx := in(s, remote)
	w.run(ctx, `{"name": "r", "task": "t", "tools": []}`)
	waitHanging(t, llm, 1)
	if w.handler.Cancel("c", "nope") || w.handler.Cancel("other", "d1") {
		t.Fatal("cancelled an unknown call")
	}
	if !w.handler.Cancel("c", "d1") {
		t.Fatal("Cancel refused a working sub-agent")
	}
	// The first code wins: the assistant's stop afterwards changes nothing.
	if w.handler.Cancel("c", "d1") {
		t.Fatal("cancelled twice")
	}
	if res := w.stopNamed(ctx, "r"); res.Output.Text != "already ended: stopped" {
		t.Fatalf("stop after the cancel %+v", res)
	}
	if res := w.waitFor(ctx, `{}`); res.Output.Text != "r (stopped: subagent.cancelled_by_user)" {
		t.Fatalf("wait %+v", res)
	}
	late := s.close()
	if string(late["d1"].Data) != `{"name":"r","state":"stopped","code":"subagent.cancelled_by_user","model":"anthropic/claude"}` {
		t.Fatalf("late %s", late["d1"].Data)
	}
	if ends := w.sink.all(); len(ends) != 1 || ends[0].Code != errcode.SubagentCancelledByUser || ends[0].Status != command.StatusCancelled {
		t.Fatalf("ends %+v", ends)
	}
}

// A cancel racing the sub-agent's own end: whichever comes first is the
// end, the other changes nothing.
func TestCancelRacingANaturalEnd(t *testing.T) {
	for range 20 {
		w := newWorld(t, llmtest.New(llmtest.Text("done")))
		s := newScope()
		ctx := in(s, remote)
		w.run(ctx, `{"name": "r", "task": "t", "tools": []}`)
		cancelled := w.handler.Cancel("c", "d1")
		res := w.waitFor(ctx, `{}`)
		switch {
		case res.Output.Text == "r (done)\ndone":
		case cancelled && res.Output.Text == "r (stopped: subagent.cancelled_by_user)":
		default:
			t.Fatalf("cancel %v, wait %+v", cancelled, res)
		}
		if w.handler.Cancel("c", "d1") {
			t.Fatal("cancelled an ended sub-agent")
		}
		s.close()
	}
}

// Each inner call of a sub-agent is a step on its delegate call: the tool,
// then "" once it returned; an unknown tool is no step.
func TestStepsOfASubAgent(t *testing.T) {
	llm := llmtest.New(
		llmtest.Calls("", llmtest.Call("1", "notes.read", `{"q": "x"}`), llmtest.Call("2", "files.delete", `{}`)),
		llmtest.Text("done"),
	)
	w := newWorld(t, llm)
	w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["notes.read"]}`)
	var got []agent.SubAgentStep
	for _, e := range w.sink.eventsCopy() {
		if step, ok := e.(agent.SubAgentStep); ok {
			got = append(got, step)
		}
	}
	want := []agent.SubAgentStep{{CallID: "d1", Name: "r", Tool: "notes.read"}, {CallID: "d1", Name: "r"}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("steps %+v", got)
	}
}

// A wait naming a sub-agent the conversation does not have is invalid,
// before it waits for anything.
func TestWaitWithAnUnknownName(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Hang()))
	s := newScope()
	ctx := in(s, remote)
	w.run(ctx, `{"name": "r", "task": "t", "tools": []}`)
	res := w.waitFor(ctx, `{"names": ["r", "nobody"]}`)
	if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, "nobody") || !strings.Contains(res.Note, "sub-agents: r") {
		t.Fatalf("wait %+v", res)
	}
	s.close()
}

// A cancelled wait returns at once, cancelled.
func TestCancelledWait(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Hang()))
	s := newScope()
	ctx, cancel := context.WithCancel(in(s, remote))
	w.run(ctx, `{"name": "r", "task": "t", "tools": []}`)
	cancel()
	if res := w.waitFor(ctx, `{}`); res.Status != command.StatusCancelled {
		t.Fatalf("wait %+v", res)
	}
	s.close()
}

// The number at once is counted per conversation: a full conversation
// refuses, another one still delegates; a name in use is refused.
func TestLimitIsCountedPerConversation(t *testing.T) {
	llm := llmtest.New(llmtest.Hang(), llmtest.Hang(), llmtest.Hang())
	w := newWorld(t, llm)
	w.limit = 1
	s := newScope()
	ctx := in(s, remote)
	if d := w.runOn(ctx, "c", `{"name": "a", "task": "t", "tools": []}`); d.Status != command.StatusSuccess {
		t.Fatalf("first %+v", d)
	}
	if d := w.runOn(ctx, "c", `{"name": "b", "task": "t", "tools": []}`); d.Status != command.StatusFailed ||
		!strings.Contains(d.Note, "subagent.limit_reached max=1") {
		t.Fatalf("over the limit %+v", d)
	}
	if d := w.runOn(ctx, "other", `{"name": "a", "task": "t", "tools": []}`); d.Status != command.StatusSuccess {
		t.Fatalf("another conversation %+v", d)
	}
	w.limit = 2
	if d := w.runOn(ctx, "c", `{"name": "a", "task": "t", "tools": []}`); d.Status != command.StatusInvalidArgs ||
		!strings.Contains(d.Note, "already") {
		t.Fatalf("a name in use %+v", d)
	}
	// Out of range, the number falls back to the default or the maximum.
	w.limit = 0
	if d := w.runOn(ctx, "c", `{"name": "b", "task": "t", "tools": []}`); d.Status != command.StatusSuccess {
		t.Fatalf("default limit %+v", d)
	}
	s.close()
	if ends := w.sink.all(); len(ends) != 3 {
		t.Fatalf("ends %+v", ends)
	}
}

// The model is discovered before it is called: a model that turns out to
// take no tools is offered none.
func TestModelIsDiscoveredBeforeTheCall(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	w.models.discover = func() { llm.WithCapabilities(ports.Capabilities{ContextWindow: 8000}) }
	if _, res := w.delegateAndWait(t, remote, `{"name": "r", "task": "t", "tools": ["notes.read"], "model": "lmstudio/qwen"}`); res.Status != command.StatusSuccess {
		t.Fatalf("result %+v", res)
	}
	if len(w.models.discovered) != 1 || w.models.discovered[0] != local {
		t.Fatalf("discovered %+v, want %+v", w.models.discovered, local)
	}
	if req, _ := llm.LastRequest(); len(req.Tools) != 0 {
		t.Fatalf("a model without tools is offered %d", len(req.Tools))
	}
}

// Set to confirm, an invalid delegation, or one over the limit, is refused
// before the user is asked; a valid one asks.
func TestInvalidDelegationRefusedBeforeApproval(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Hang()), subagent.Name, "confirm")
	s := newScope()
	ctx := in(s, local)
	for _, args := range []string{
		`{"name": "r", "task": "  ", "tools": []}`,
		`{"name": "r", "task": "t", "tools": ["files.move"]}`,
		`{"name": "r", "task": "t", "tools": ["core.delegate"]}`,
		`{"name": "r", "task": "t", "tools": ["core.subagent_wait"]}`,
		`{"name": "r", "task": "t", "tools": [], "model": "mistral/large"}`,
		`{"name": "r", "task": "t", "tools": [], "model": "anthropic/claude"}`,
	} {
		if res := w.run(ctx, args); res.Status != command.StatusInvalidArgs {
			t.Fatalf("%s: %+v", args, res)
		}
	}
	if n := len(w.env.Approver.Requests()); n != 0 {
		t.Fatalf("the user was asked %d times", n)
	}
	w.limit = 1
	if res := w.run(ctx, `{"name": "r", "task": "t", "tools": []}`); res.Status != command.StatusSuccess {
		t.Fatalf("valid: %+v", res)
	}
	if res := w.run(ctx, `{"name": "s", "task": "t", "tools": []}`); res.Status != command.StatusFailed {
		t.Fatalf("over the limit: %+v", res)
	}
	if res := w.run(ctx, `{"name": "r", "task": "t", "tools": []}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("name in use: %+v", res)
	}
	if n := len(w.env.Approver.Requests()); n != 1 {
		t.Fatalf("the user was asked %d times", n)
	}
	s.close()
}

// The wait outlasts a sub-agent's lifetime: a sub-agent that runs out of it
// is reported stopped, never the wait timed out.
func TestWaitOutlastsTheLifetime(t *testing.T) {
	if subagent.WaitTimeout <= subagent.Timeout {
		t.Fatalf("wait %s, lifetime %s", subagent.WaitTimeout, subagent.Timeout)
	}
}

// A name is free again once its sub-agent ended and a wait read it, in the
// same message.
func TestNameReusedOnceReadInTheSameMessage(t *testing.T) {
	w := newWorld(t, llmtest.New(llmtest.Text("first"), llmtest.Text("second")))
	s := newScope()
	ctx := in(s, remote)
	args := `{"name": "r", "task": "t", "tools": []}`
	if d := w.run(ctx, args); d.Status != command.StatusSuccess {
		t.Fatalf("first %+v", d)
	}
	if res := w.waitFor(ctx, `{"names": ["r"]}`); res.Output.Text != "r (done)\nfirst" {
		t.Fatalf("first wait %+v", res)
	}
	if d := w.run(ctx, args); d.Status != command.StatusSuccess {
		t.Fatalf("second %+v", d)
	}
	if res := w.waitFor(ctx, `{}`); res.Output.Text != "r (done)\nsecond" {
		t.Fatalf("second wait %+v", res)
	}
	late := s.close()
	if len(late) != 2 || string(late["d2"].Data) != `{"name":"r","state":"done","model":"anthropic/claude"}` {
		t.Fatalf("late %+v", late)
	}
}

// A delegation once the message ended fails closed: no sub-agent starts,
// and its name stays free.
func TestDelegationAfterTheMessageEndedFails(t *testing.T) {
	llm := llmtest.New(llmtest.Text("done"))
	w := newWorld(t, llm)
	s := newScope()
	s.close()
	res := w.run(in(s, remote), `{"name": "r", "task": "t", "tools": []}`)
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, "no message") {
		t.Fatalf("delegate %+v", res)
	}
	if len(llm.Requests()) != 0 || w.handler.Cancel("c", "d1") {
		t.Fatal("a sub-agent started")
	}
	live := newScope()
	if d := w.run(in(live, remote), `{"name": "r", "task": "t", "tools": []}`); d.Status != command.StatusSuccess {
		t.Fatalf("the name stayed taken: %+v", d)
	}
	live.close()
}
