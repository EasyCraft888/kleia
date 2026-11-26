package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of the background sub-agents (E37-3), on the delegation world of
// delegation_steps_test.go, which runs on the sub-agent tools of
// subagent_seam_test.go (delegate, wait, stop).
//
// Each sub-agent named by the scenario has its own script, recognised by
// its task (the delegate calls of the assistant's table). A script can wait
// for a condition before answering (the assistant's model called n times,
// another sub-agent ended): that is what holds two sub-agents at work at
// the same moment, and what tells a delegation that returns at once from
// one that blocks. A sub-agent works from its first model call to its end,
// as the interface is told it (subagent_ended).
//
// What the frontend reads is read on the wire: the pending validations of
// the real wails ApprovalService (callId, chain), the subagent_ended events
// through wails.NewAgentEvent, the reopened conversation through the chat
// service.

// defaultSubAgentsAtOnce is the number of sub-agents at once the user never
// changed (ports.DefaultSubAgentsParallel once it exists).
const defaultSubAgentsAtOnce = 3

// dialogSettle is how long the user lets the validation dialog fill before
// answering the oldest confirmation, when fewer than two are waiting.
const dialogSettle = 300 * time.Millisecond

// namedSub is the script of one sub-agent, by its name.
type namedSub struct {
	name  string
	llm   *llmtest.LLM
	world *background
	// gates are the conditions to meet before answering a turn (from 0).
	gates map[int]func() bool
	// hangs are the turns (from 0) that stay blocked until the sub-agent
	// is stopped.
	hangs map[int]int

	mu    sync.Mutex
	calls int
}

func (s *namedSub) turns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// complete plays the sub-agent's turn once its condition is met.
func (s *namedSub) complete(ctx context.Context, m *scriptedModel, req ports.Request) (<-chan ports.Event, error) {
	s.mu.Lock()
	turn := s.calls
	s.calls++
	s.mu.Unlock()
	if turn == 0 {
		s.world.started(s.name)
	}
	if gate := s.gates[turn]; gate != nil {
		// A held first turn also waits for every running sub-agent of the
		// scenario to have started: overlap by construction, not by timing.
		cond := gate
		if turn == 0 {
			cond = func() bool { return gate() && s.world.allStarted() }
		}
		if err := until(ctx, cond); err != nil {
			return nil, fmt.Errorf("sub-agent %s, turn %d: %w", s.name, turn+1, err)
		}
	}
	events, err := s.llm.Complete(ctx, req)
	if _, hang := s.hangs[turn]; hang && err == nil {
		s.world.hung(s.name)
	}
	return m.spend(ctx, events, err)
}

// until waits for cond, the cancellation, or the scenario's patience.
func until(ctx context.Context, cond func() bool) error {
	deadline := time.After(waitTimeout)
	for !cond() {
		select {
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // the cancellation as is
		case <-deadline:
			return errors.New("the condition was never met")
		case <-time.After(5 * time.Millisecond):
		}
	}
	return nil
}

// subEnd is the end of a sub-agent, as the interface is told it.
type subEnd struct {
	CallID    string `json:"callId"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Result    string `json:"result"`
	Untrusted bool   `json:"untrusted"`
	Error     *struct {
		Code string `json:"code"`
	} `json:"error"`
}

func (e subEnd) code() string {
	if e.Error == nil {
		return ""
	}
	return e.Error.Code
}

// endWords are the ends of a sub-agent as the scenarios write them.
var endWords = map[string]func(subEnd) bool{
	"succeeded": func(e subEnd) bool { return e.Status == string(command.StatusSuccess) },
	"failed": func(e subEnd) bool {
		return e.Status != string(command.StatusSuccess) && !strings.HasPrefix(e.code(), "subagent.stopped") &&
			e.code() != "subagent.cancelled_by_user"
	},
	"cancelled by the user":     func(e subEnd) bool { return e.code() == "subagent.cancelled_by_user" },
	"stopped by the assistant":  func(e subEnd) bool { return e.code() == "subagent.stopped" },
	"stopped, the answer ended": func(e subEnd) bool { return e.code() == "subagent.stopped_answer_ended" },
}

// waitSections are the heads of a sub-agent's section in the wait's
// result, by end.
var waitSections = map[string]string{
	"succeeded":                 " (done)",
	"failed":                    " (failed",
	"stopped by the assistant":  " (stopped",
	"stopped, the answer ended": " (stopped",
	"cancelled by the user":     " (stopped",
}

// background is the state of the background sub-agents of a scenario.
type background struct {
	w *delegationWorld

	limit          int                    // the user's number at once; 0: never chosen
	subs           map[string]*namedSub   // the scripts, by name
	tasks          map[string]string      // the names, by task
	assistantGates map[int]func() bool    // conditions before the assistant's turn n
	dialog         *wails.ApprovalService // the validation dialog, when the user answers there
	silent         bool                   // the user leaves the dialog unanswered
	module         subagents              // the sub-agent module of the conversation

	mu        sync.Mutex
	working   map[string]bool
	entered   map[string]bool // the sub-agents that made their first model call
	launched  map[string]bool // the sub-agents whose delegation succeeded
	hanging   map[string]bool
	ends      []subEnd
	maxAtOnce int
	dialogMax int
	seen      map[string]map[string]any // the pending validations, by id, as JSON
	delegates map[string]string         // the delegate call ids, by sub-agent name
	steps     []map[string]any          // the subagent_step payloads, as JSON
	cancelled *bool                     // the answer of the user's cancel
}

func newBackground(w *delegationWorld) *background {
	return &background{
		w: w, subs: map[string]*namedSub{}, tasks: map[string]string{}, assistantGates: map[int]func() bool{},
		working: map[string]bool{}, entered: map[string]bool{}, launched: map[string]bool{}, hanging: map[string]bool{}, seen: map[string]map[string]any{},
		delegates: map[string]string{},
	}
}

// maxParallel is the number of sub-agents at once, read at each delegation.
func (b *background) maxParallel() int {
	if b.limit > 0 {
		return b.limit
	}
	return defaultSubAgentsAtOnce
}

// delegateHandlers are the sub-agent tools of the scenario: delegate, wait
// and stop. A scenario that declares a catalog of agents (E39-1) builds them
// on it.
func (w *delegationWorld) delegateHandlers(reg agent.Tools, usage session.Usage) ([]command.Handler, error) {
	if agentCatalog.declared() {
		module, err := newSubagentsWithCatalog(reg, delegationModels{w}, usage, w.bg.sink, w.bg.maxParallel, agentCatalog.spec())
		if err != nil {
			return nil, err
		}
		w.bg.module = module
		return subagentHandlers(module), nil
	}
	w.bg.module = newSubagents(reg, delegationModels{w}, usage, w.bg.sink, w.bg.maxParallel)
	return subagentHandlers(w.bg.module), nil
}

// learnTasks reads the names and tasks of the delegate calls of the
// assistant's table.
func (b *background) learnTasks(table *godog.Table) error {
	for _, row := range table.Rows[1:] {
		m := callRe.FindStringSubmatch(row.Cells[1].Value)
		if m == nil || m[1] != delegateTool {
			continue
		}
		var args struct {
			Name string `json:"name"`
			Task string `json:"task"`
		}
		if err := json.Unmarshal([]byte(m[2]), &args); err != nil {
			return fmt.Errorf("delegate call %s: %w", m[2], err)
		}
		if other, ok := b.tasks[args.Task]; ok && other != args.Name {
			return fmt.Errorf("the task %q is given to %q and %q", args.Task, other, args.Name)
		}
		b.tasks[args.Task] = args.Name
	}
	return nil
}

// subFor is the script of the sub-agent a request comes from, nil when the
// scenario names none.
func (b *background) subFor(req ports.Request) *namedSub {
	if len(b.subs) == 0 || len(req.Messages) == 0 {
		return nil
	}
	first := conversation.Text(req.Messages[0])
	for task, name := range b.tasks {
		if strings.Contains(first, task) {
			return b.subs[name]
		}
	}
	return nil
}

// beforeAssistant holds the assistant's turn until its condition is met.
func (b *background) beforeAssistant(ctx context.Context, m *scriptedModel) error {
	turn := len(m.assistant.Requests()) + 1
	gate := b.assistantGates[turn]
	if gate == nil {
		return nil
	}
	if err := until(ctx, gate); err != nil {
		return fmt.Errorf("the assistant's turn %d: %w", turn, err)
	}
	return nil
}

func (b *background) started(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.working[name] = true
	b.entered[name] = true
	b.maxAtOnce = max(b.maxAtOnce, len(b.working))
}

// allStarted: every scripted sub-agent whose delegation succeeded so far
// has made its first model call.
func (b *background) allStarted() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for name := range b.launched {
		if _, scripted := b.subs[name]; scripted && !b.entered[name] {
			return false
		}
	}
	return true
}

func (b *background) hung(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.hanging[name] = true
}

// allHanging: every scripted sub-agent with a hanging turn is blocked on it.
func (b *background) allHanging() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, s := range b.subs {
		if len(s.hangs) > 0 {
			n++
		}
	}
	return n > 0 && len(b.hanging) == n
}

// askThenStop sends the user's message and stops it once cond holds.
func (w *delegationWorld) askThenStop(ctx context.Context, text string, cond func() bool) error {
	if err := w.start(ctx); err != nil {
		return err
	}
	done, err := w.manager.Start(ctx, delegationConversation, text)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	w.requested = true
	defer w.bg.answerDialog()()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		if until(ctx, cond) == nil {
			w.manager.Cancel(delegationConversation)
		}
	}()
	select {
	case w.outcome = <-done:
	case <-time.After(waitTimeout):
		w.manager.Cancel(delegationConversation)
		<-stopped
		return errors.New("the request did not end")
	}
	<-stopped
	if !w.bg.allHanging() {
		return fmt.Errorf("the request ended before the sub-agents worked: %s", outcomeText(w.outcome))
	}
	return nil
}

func (b *background) ended(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.ContainsFunc(b.ends, func(e subEnd) bool { return e.Name == name })
}

// sink receives the events of the loop and of the sub-agents: the end of a
// sub-agent is read as the interface reads it.
func (b *background) sink(conv ports.ConversationID, e agent.Event) {
	if f, ok := e.(agent.ToolCallFinished); ok && f.Name == delegateTool && f.Status == command.StatusSuccess {
		b.mu.Lock()
		for name, id := range b.delegates {
			if id == f.CallID {
				b.launched[name] = true
			}
		}
		b.mu.Unlock()
	}
	if c, ok := e.(agent.ToolCallStarted); ok && c.Call.Name == delegateTool {
		var args struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(c.Call.Args, &args) == nil {
			b.mu.Lock()
			b.delegates[args.Name] = c.Call.ID
			b.mu.Unlock()
		}
	}
	ev := wails.NewAgentEvent(conv, e)
	if ev.Kind != "subagent_ended" && ev.Kind != "subagent_step" {
		return
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	if ev.Kind == "subagent_step" {
		var wire struct {
			Step map[string]any `json:"step"`
		}
		if json.Unmarshal(raw, &wire) == nil {
			b.mu.Lock()
			b.steps = append(b.steps, wire.Step)
			b.mu.Unlock()
		}
		return
	}
	var wire struct {
		SubAgent *subEnd `json:"subAgent"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.SubAgent == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.ContainsFunc(b.ends, func(x subEnd) bool { return x.CallID == wire.SubAgent.CallID }) {
		return
	}
	b.ends = append(b.ends, *wire.SubAgent)
	delete(b.working, wire.SubAgent.Name)
}

func (b *background) endsCopy() []subEnd {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.ends)
}

// answerDialog plays the user in the validation dialog while the request
// runs: it lets the queue fill (two confirmations, or a pause), approves
// the oldest one, and so on. The returned func stops it.
func (b *background) answerDialog() func() {
	if b.dialog == nil {
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		size, since := -1, time.Now()
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
			}
			pending := b.dialog.Pending()
			b.record(pending)
			if len(pending) != size {
				size, since = len(pending), time.Now()
			}
			if b.silent || len(pending) == 0 || (len(pending) < 2 && time.Since(since) < dialogSettle) {
				continue
			}
			_ = b.dialog.Respond(pending[0].ID, wails.ApprovalResponse{Verdict: string(ports.VerdictApproved)})
			size = -1
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

// record keeps the pending validations as their JSON reaches the frontend.
func (b *background) record(pending []wails.PendingApproval) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.dialogMax = max(b.dialogMax, len(pending))
	for _, p := range pending {
		if _, ok := b.seen[p.ID]; ok {
			continue
		}
		raw, err := json.Marshal(p)
		if err != nil {
			continue
		}
		var v map[string]any
		if json.Unmarshal(raw, &v) == nil {
			b.seen[p.ID] = v
		}
	}
}

// delegateCalls are the delegate calls of the assistant, in order: id and
// sub-agent name.
func (w *delegationWorld) delegateCalls() ([][2]string, error) {
	m, err := w.model(w.parent)
	if err != nil {
		return nil, err
	}
	req, ok := m.assistant.LastRequest()
	if !ok {
		return nil, errors.New("the assistant's model was not called")
	}
	var out [][2]string
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			c, ok := p.(ports.ToolCallPart)
			if !ok || c.Name != delegateTool {
				continue
			}
			var args struct {
				Name string `json:"name"`
			}
			_ = json.Unmarshal(c.Args, &args)
			out = append(out, [2]string{c.ID, args.Name})
		}
	}
	return out, nil
}

// wireChain renders the chain of a pending validation ("agent:agent",
// "subagent:minutes") as the scenarios write it.
func wireChain(v any) string {
	list, _ := v.([]any)
	links := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		kind, id, _ := strings.Cut(s, ":")
		if id == "" || id == kind {
			links = append(links, kind)
			continue
		}
		links = append(links, kind+":"+id)
	}
	return strings.Join(links, " > ")
}

// waitResult is the result of the wait fed back at a turn of the assistant.
func (w *delegationWorld) waitResult(turn int) (ports.ToolResultPart, error) {
	req, err := w.assistantRequest(turn)
	if err != nil {
		return ports.ToolResultPart{}, err
	}
	names := map[string]string{}
	var found *ports.ToolResultPart
	for _, msg := range req.Messages {
		for _, p := range msg.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				names[p.ID] = p.Name
			case ports.ToolResultPart:
				if names[p.CallID] == "core.subagent_wait" {
					found = &p
				}
			}
		}
	}
	if found == nil {
		return ports.ToolResultPart{}, fmt.Errorf("no result of core.subagent_wait reaches the assistant's model at turn %d", turn)
	}
	return *found, nil
}

func backgroundSteps(sc *godog.ScenarioContext) {
	// The user's choices.
	step(sc, `^the user lets at most (\d+) sub-agents work at once$`, func(n int) { delegation.bg.limit = n })
	step(sc, `^the user answers each confirmation in the validation dialog, approving it$`, func() {
		delegation.bg.dialog = wails.NewApprovalService(nil)
	})

	// The sub-agents' scripts.
	step(sc, `^the sub-agent "([^"]+)" answers in turn:$`, func(name string, table *godog.Table) error {
		b := delegation.bg
		if _, ok := b.subs[name]; ok {
			return fmt.Errorf("the sub-agent %q is scripted twice", name)
		}
		turns, hangs, err := parseTurns(table)
		if err != nil {
			return err
		}
		llm := llmtest.New()
		llm.Push(turns...)
		b.subs[name] = &namedSub{name: name, llm: llm, world: b, gates: map[int]func() bool{}, hangs: hangs}
		return nil
	})
	step(sc, `^the user requests "([^"]*)" then stops the request while the assistant waits for its sub-agents$`,
		func(ctx context.Context, text string) error {
			w := delegation
			return w.askThenStop(ctx, text, func() bool {
				m, ok := w.models[w.parent]
				return ok && len(m.assistant.Requests()) >= 2 && w.bg.allHanging()
			})
		})
	assistantCalled := func(n int) func() bool {
		return func() bool {
			m, ok := delegation.models[delegation.parent]
			return ok && len(m.assistant.Requests()) >= n
		}
	}
	step(sc, `^the sub-agents answer only once the assistant's model has been called (\d+) times$`, func(n int) error {
		if len(delegation.bg.subs) == 0 {
			return errors.New("no sub-agent scripted yet")
		}
		for _, s := range delegation.bg.subs {
			s.gates[0] = assistantCalled(n)
		}
		return nil
	})
	step(sc, `^the sub-agent "([^"]+)" answers only once (?:the assistant's model has been called (\d+) times|the sub-agent "([^"]+)" has ended)$`,
		func(name, calls, other string) error {
			s, ok := delegation.bg.subs[name]
			if !ok {
				return fmt.Errorf("the sub-agent %q is not scripted", name)
			}
			if other != "" {
				s.gates[0] = func() bool { return delegation.bg.ended(other) }
				return nil
			}
			n, err := strconv.Atoi(calls)
			if err != nil {
				return err
			}
			s.gates[0] = assistantCalled(n)
			return nil
		})
	step(sc, `^the assistant's model answers its turn (\d+) only once the sub-agent "([^"]+)" (?:has ended|is on its turn (\d+))$`,
		func(turn int, name, on string) error {
			b := delegation.bg
			if on == "" {
				b.assistantGates[turn] = func() bool { return b.ended(name) }
				return nil
			}
			s, ok := b.subs[name]
			if !ok {
				return fmt.Errorf("the sub-agent %q is not scripted", name)
			}
			k, err := strconv.Atoi(on)
			if err != nil {
				return err
			}
			b.assistantGates[turn] = func() bool { return s.turns() >= k }
			return nil
		})

	// Checks: the sub-agents at work and their ends.
	step(sc, `^(\d+) sub-agents worked at the same moment, never more$`, func(n int) error {
		b := delegation.bg
		b.mu.Lock()
		got := b.maxAtOnce
		b.mu.Unlock()
		if got != n {
			return fmt.Errorf("at most %d sub-agent(s) worked at the same moment, expected %d (request: %s)", got, n, outcomeText(delegation.outcome))
		}
		return nil
	})
	step(sc, `^the interface is told the end of the sub-agents:$`, func(table *godog.Table) error {
		ends := delegation.bg.endsCopy()
		calls, err := delegation.delegateCalls()
		if err != nil {
			return err
		}
		if len(ends) != len(table.Rows)-1 {
			return fmt.Errorf("the interface was told %d end(s) of sub-agents %+v, expected %d (request: %s)",
				len(ends), ends, len(table.Rows)-1, outcomeText(delegation.outcome))
		}
		for _, row := range table.Rows[1:] {
			name, word := row.Cells[0].Value, row.Cells[1].Value
			is, err := lookup(endWords, "end", word)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(ends, func(e subEnd) bool { return e.Name == name })
			if i < 0 {
				return fmt.Errorf("no end of the sub-agent %q among %+v", name, ends)
			}
			e := ends[i]
			if !is(e) {
				return fmt.Errorf("the sub-agent %q ended with %q (%q), expected %q", name, e.Status, e.code(), word)
			}
			if !slices.Contains(calls, [2]string{e.CallID, name}) {
				return fmt.Errorf("the end of %q carries the call %q, not one of its delegate calls %q", name, e.CallID, calls)
			}
		}
		return nil
	})
	step(sc, `^at turn (\d+), the wait returns:$`, func(turn int, table *godog.Table) error {
		r, err := delegation.waitResult(turn)
		if err != nil {
			return err
		}
		if r.IsError {
			return fmt.Errorf("the wait failed: %q", r.Content)
		}
		for _, row := range table.Rows[1:] {
			name, word, extract := row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value
			head, err := lookup(waitSections, "end", word)
			if err != nil {
				return err
			}
			at := strings.Index(r.Content, name+head)
			if at < 0 || !strings.Contains(r.Content[at:], extract) {
				return fmt.Errorf("the wait returns %q, expected a section %q holding %q", r.Content, name+head, extract)
			}
		}
		return nil
	})
	step(sc, `^the result of the wait reaches the assistant's model as external content$`, func() error {
		m, err := delegation.model(delegation.parent)
		if err != nil {
			return err
		}
		r, err := delegation.waitResult(len(m.assistant.Requests()))
		if err != nil {
			return err
		}
		if !r.Untrusted {
			return fmt.Errorf("the wait's result %q reaches the model as trusted content", r.Content)
		}
		return nil
	})
	step(sc, `^the sub-agent "([^"]+)" is offered only the tools "([^"]+)"$`, func(name, list string) error {
		s, ok := delegation.bg.subs[name]
		if !ok {
			return fmt.Errorf("the sub-agent %q is not scripted", name)
		}
		want := strings.Split(list, ", ")
		slices.Sort(want)
		reqs := s.llm.Requests()
		if len(reqs) == 0 {
			return fmt.Errorf("the sub-agent %q never worked (request: %s)", name, outcomeText(delegation.outcome))
		}
		for i, req := range reqs {
			got := make([]string, 0, len(req.Tools))
			for _, t := range req.Tools {
				got = append(got, t.Name)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				return fmt.Errorf("turn %d: the sub-agent %q is offered %q, expected %q", i+1, name, got, want)
			}
		}
		return nil
	})

	// Checks: the confirmations.
	step(sc, `^the validation dialog held (\d+) confirmations at once$`, func(n int) error {
		b := delegation.bg
		b.mu.Lock()
		got := b.dialogMax
		b.mu.Unlock()
		if got != n {
			return fmt.Errorf("the validation dialog held at most %d confirmation(s) at once, expected %d", got, n)
		}
		return nil
	})
	step(sc, `^the validation dialog showed these confirmations:$`, func(table *godog.Table) error {
		b := delegation.bg
		calls, err := delegation.delegateCalls()
		if err != nil {
			return err
		}
		b.mu.Lock()
		seen := make([]map[string]any, 0, len(b.seen))
		for _, v := range b.seen {
			seen = append(seen, v)
		}
		b.mu.Unlock()
		describe := func(v map[string]any) string {
			return fmt.Sprintf("%v by %q on the call %v", v["tool"], wireChain(v["chain"]), v["callId"])
		}
		got := make([]string, 0, len(seen))
		for _, v := range seen {
			got = append(got, describe(v))
		}
		if len(seen) != len(table.Rows)-1 {
			return fmt.Errorf("the dialog showed %q, expected %d confirmation(s)", got, len(table.Rows)-1)
		}
		for _, row := range table.Rows[1:] {
			n, err := strconv.Atoi(row.Cells[2].Value)
			if err != nil || n < 1 || n > len(calls) {
				return fmt.Errorf("delegate call %q: the assistant made %d", row.Cells[2].Value, len(calls))
			}
			want := map[string]any{"tool": row.Cells[0].Value, "chain": row.Cells[1].Value, "callId": calls[n-1][0]}
			if !slices.ContainsFunc(seen, func(v map[string]any) bool {
				return v["tool"] == want["tool"] && wireChain(v["chain"]) == want["chain"] && v["callId"] == want["callId"]
			}) {
				return fmt.Errorf("the dialog showed %q, expected %s by %q on the call %s", got, want["tool"], want["chain"], want["callId"])
			}
		}
		return nil
	})
	step(sc, `^the tool "([^"]+)" ran (\d+) times$`, func(name string, n int) error {
		h, err := world.handler(name)
		if err != nil {
			return err
		}
		if got := len(h.Calls()); got != n {
			return fmt.Errorf("%s ran %d time(s), expected %d", name, got, n)
		}
		return nil
	})
	step(sc, `^the validations requested are:$`, func(table *godog.Table) error {
		reqs := world.approver.Requests()
		got := make([]string, 0, len(reqs))
		for _, r := range reqs {
			got = append(got, fmt.Sprintf("%s because of %s by %q", r.Tool, r.Reason, chainText(r.Chain)))
		}
		if len(reqs) != len(table.Rows)-1 {
			return fmt.Errorf("validations requested: %q, expected %d", got, len(table.Rows)-1)
		}
		for i, row := range table.Rows[1:] {
			reason, err := lookup(reasons, "reason", row.Cells[1].Value)
			if err != nil {
				return err
			}
			r := reqs[i]
			if r.Tool != row.Cells[0].Value || r.Reason != reason || chainText(r.Chain) != row.Cells[2].Value {
				return fmt.Errorf("validations requested: %q, expected %s because of %s by %q at %d",
					got, row.Cells[0].Value, reason, row.Cells[2].Value, i+1)
			}
		}
		return nil
	})

	// Checks: the reopened conversation.
	step(sc, `^once the conversation is reopened, the delegate call of "([^"]+)" shows the state "([^"]+)"(?: with the code "([^"]+)")?$`,
		func(ctx context.Context, name, state, code string) error {
			calls, err := delegation.reopenedDelegates(ctx)
			if err != nil {
				return err
			}
			raw, ok := calls[name]
			if !ok {
				return fmt.Errorf("no delegate call of %q in the reopened conversation", name)
			}
			var data delegateData
			_ = json.Unmarshal(raw, &data)
			if data.State != state || data.Code != code {
				return fmt.Errorf("the reopened delegate call of %q shows %s, expected the state %q with the code %q", name, raw, state, code)
			}
			return nil
		})

	runningSubAgentSteps(sc)
	subAgentSettingsSteps(sc)
}

// delegateData is the data of a delegate call, as the frontend reads it.
type delegateData struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Code  string `json:"code"`
	Model string `json:"model"`
}

// reopenedDelegates reopens the user's conversation and returns the data
// of its delegate calls, by sub-agent name.
func (w *delegationWorld) reopenedDelegates(ctx context.Context) (map[string]json.RawMessage, error) {
	if w.manager == nil {
		return nil, errors.New("no request sent")
	}
	view, err := wails.NewChatService(w.manager, w.conversations, nil, nil, w.settings).Open(ctx, string(delegationConversation))
	if err != nil {
		return nil, fmt.Errorf("reopening: %w", err)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	var reopened struct {
		Messages []struct {
			ToolCalls []struct {
				Name string          `json:"name"`
				Args json.RawMessage `json:"args"`
				Data json.RawMessage `json:"data"`
			} `json:"toolCalls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &reopened); err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, m := range reopened.Messages {
		for _, c := range m.ToolCalls {
			var args struct {
				Name string `json:"name"`
			}
			if c.Name == delegateTool && json.Unmarshal(c.Args, &args) == nil {
				out[args.Name] = c.Data
			}
		}
	}
	return out, nil
}

// subAgentSettings is the Sub-agents section of the settings, on a real
// settings file.
type subAgentSettings struct {
	dir     string
	store   *yamlconfig.Store
	service *wails.SettingsService
	refused error
	loadErr error // the load of the settings file (E39-2)
	// userAgents: the scenario has agents of its own (E39-3), in the
	// configuration folder dir.
	userAgents bool
}

func subAgentSettingsSteps(sc *godog.ScenarioContext) {
	var w *subAgentSettings
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &subAgentSettings{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.dir != "" {
			_ = os.RemoveAll(w.dir)
		}
		return ctx, nil
	})
	step(sc, `^the user never chose the number of sub-agents at once$`, func(ctx context.Context) error {
		dir, err := os.MkdirTemp("", "kleia-subagents")
		if err != nil {
			return err
		}
		w.dir = dir
		w.store = yamlconfig.New(filepath.Join(dir, "config.yaml"))
		if _, err := w.store.Load(ctx); err != nil {
			return err
		}
		w.service = subAgentSettingsService(w.store)
		return nil
	})
	step(sc, `^the user saves (-?\d+) sub-agents at once in the settings$`, func(n int) error {
		w.refused = saveSubAgents(w.service, n)
		if errors.Is(w.refused, errSubAgentSettingsNotWired) {
			return w.refused
		}
		return nil
	})
	step(sc, `^the settings show (\d+) sub-agents at once$`, func(ctx context.Context, n int) error {
		raw, err := json.Marshal(w.service.Get(ctx))
		if err != nil {
			return err
		}
		var view struct {
			SubAgents *struct {
				MaxParallel int `json:"maxParallel"`
			} `json:"subAgents"`
		}
		if err := json.Unmarshal(raw, &view); err != nil {
			return err
		}
		if view.SubAgents == nil || view.SubAgents.MaxParallel != n {
			return fmt.Errorf("the settings show the sub-agents %+v, expected %d at once (save: %w)", view.SubAgents, n, w.refused)
		}
		return nil
	})
	fileSetting := func() (*int, error) {
		data, err := os.ReadFile(w.store.Path())
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var file struct {
			SubAgents *struct {
				MaxParallel *int `yaml:"max_parallel"`
			} `yaml:"subagents"`
		}
		if err := yaml.Unmarshal(data, &file); err != nil {
			return nil, err
		}
		if file.SubAgents == nil {
			return nil, nil
		}
		return file.SubAgents.MaxParallel, nil
	}
	step(sc, `^the configuration file sets the sub-agents at once to (\d+)$`, func(n int) error {
		got, err := fileSetting()
		if err != nil {
			return err
		}
		if got == nil || *got != n {
			return fmt.Errorf("the configuration file sets subagents.max_parallel to %v, expected %d", got, n)
		}
		return nil
	})
	step(sc, `^the configuration file does not set the sub-agents at once$`, func() error {
		got, err := fileSetting()
		if err != nil {
			return err
		}
		if got != nil {
			return fmt.Errorf("the configuration file sets subagents.max_parallel to %d", *got)
		}
		return nil
	})
	step(sc, `^the settings refuse it with the error code "([^"]+)" and the maximum (\d+)$`, func(code string, limit int) error {
		got := wails.Classify(w.refused)
		if got == nil || string(got.Code) != code || got.Params["max"] != strconv.Itoa(limit) {
			return fmt.Errorf("refusal %w, expected %s with the maximum %d", w.refused, code, limit)
		}
		return nil
	})
	agentSwitchSteps(sc, func() *subAgentSettings { return w })
	userAgentSteps(sc, func() *subAgentSettings { return w })
	agentDraftSteps(sc, func() *subAgentSettings { return w })
}
