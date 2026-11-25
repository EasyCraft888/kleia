package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the delegation to a sub-agent (E37-1): the real session, agent
// loop and security core of the shared world, with the delegate tool wired
// through subagent_seam_test.go, on models scripted with llmtest.
//
// The usage of the sub-agents (E37-2): a scenario that sets a price list or a
// budget runs on the real cost.Tracker over a real SQLite ledger, which also
// holds the conversation (the delegate's result is saved with its usage); the
// tracker is the session's and the delegate's, behind a spy that keeps each
// record. The answer's line, the header total and the costs screen are read
// through the wails services, as their JSON reaches the frontend.
//
// Each offered model has two scripts: the assistant's (requests carrying the
// conversation's system prompt) and the sub-agents' (every other request),
// so a sub-agent on the conversation's own model plays its own turns. The
// tables follow the grammar of the agent loop (agent_steps_test.go).

// delegationSystem is the system prompt of the user's conversation: what
// tells the assistant's requests from a sub-agent's.
const delegationSystem = "You are Kleia."

// delegationConversation is the user's conversation.
const delegationConversation = ports.ConversationID("parent")

// delegationNow is the reference date of the scenarios.
var delegationNow = time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

// scriptedModel is an offered model: the assistant's script, the
// sub-agents' script, and the sub-agents' turns that hang or are slow.
type scriptedModel struct {
	info      session.ModelInfo
	assistant *llmtest.LLM
	sub       *llmtest.LLM
	world     *delegationWorld

	mu       sync.Mutex
	subCalls int
	hangs    map[int]bool
	slow     bool
}

// id is the model as the scenarios write it: "provider/model".
func (m *scriptedModel) id() string { return m.info.Provider + "/" + m.info.Model.Model }

// spend gives every call of the stream the usage the scenario set for the
// model, if any.
func (m *scriptedModel) spend(ctx context.Context, events <-chan ports.Event, err error) (<-chan ports.Event, error) {
	u, ok := m.world.spending(m.id())
	if err != nil || !ok {
		return events, err
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		for e := range events {
			if d, done := e.(ports.Done); done {
				d.Usage = u
				e = d
			}
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, nil
}

func (m *scriptedModel) Capabilities() ports.Capabilities {
	return ports.Capabilities{Tools: true, ContextWindow: 200_000}
}

// Complete routes the request to the assistant's script or the sub-agents'.
func (m *scriptedModel) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	if req.System == delegationSystem {
		events, err := m.assistant.Complete(ctx, req)
		return m.spend(ctx, events, err)
	}
	m.mu.Lock()
	turn := m.subCalls
	m.subCalls++
	hang, slow := m.hangs[turn], m.slow
	m.mu.Unlock()
	if slow {
		select {
		case <-time.After(3 * testTimeout):
		case <-ctx.Done():
			return nil, ctx.Err() //nolint:wrapcheck // the cancellation as is
		}
	}
	events, err := m.sub.Complete(ctx, req)
	if hang && err == nil {
		select {
		case m.world.blocked <- struct{}{}:
		default:
		}
	}
	return m.spend(ctx, events, err)
}

// delegationModels are the offered models (session.Models).
type delegationModels struct{ w *delegationWorld }

func (m delegationModels) Available() []session.ModelInfo {
	out := make([]session.ModelInfo, 0, len(m.w.order))
	for _, id := range m.w.order {
		out = append(out, m.w.models[id].info)
	}
	return out
}

func (delegationModels) Discover(context.Context, session.Model) {}

func (m delegationModels) LLM(provider, model string) (ports.LLM, error) {
	s, ok := m.w.models[provider+"/"+model]
	if !ok {
		return nil, fmt.Errorf("model %s/%s not offered", provider, model)
	}
	return s, nil
}

func (m delegationModels) Default() (session.Model, bool) {
	if len(m.w.order) == 0 {
		return session.Model{}, false
	}
	return m.w.models[m.w.order[0]].info.Model, true
}

// delegationWorld is the state of a delegation scenario.
type delegationWorld struct {
	models    map[string]*scriptedModel
	order     []string
	parent    string // the conversation's model, "provider/model"
	scratch   bool   // the assistant has the scratchpad tools
	store     *memstore.Store
	manager   *session.Manager
	blocked   chan struct{} // a sub-agent's model hangs
	outcome   error
	requested bool

	// The usage (E37-2): set by the scenario, read by the tracker.
	prices        []ports.PriceRule
	budget        *ports.BudgetConfig
	spends        map[string]ports.Usage // the usage of each call, by model
	conversations ports.ConversationStore
	ledger        *sqlite.Store
	tracker       *cost.Tracker
	usage         *usageSpy

	mu       sync.Mutex
	finished []agent.ToolCallFinished
	alerts   []ports.Notification
}

// priced: the scenario counts the usage.
func (w *delegationWorld) priced() bool { return len(w.prices) > 0 || w.budget != nil }

func (w *delegationWorld) settings() ports.Settings {
	return ports.Settings{Pricing: w.prices, Budget: w.budget}
}

func (w *delegationWorld) spending(id string) (ports.Usage, bool) {
	u, ok := w.spends[id]
	return u, ok
}

// Notify receives the tracker's budget alerts.
func (w *delegationWorld) Notify(_ context.Context, n ports.Notification) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.alerts = append(w.alerts, n)
	return nil
}

// delegatedUsage is a usage the tracker was asked to record.
type delegatedUsage struct {
	conv            ports.ConversationID
	provider, model string
	usage           ports.Usage
}

// usageSpy is the tracker, keeping what it is asked to record.
type usageSpy struct {
	tracker *cost.Tracker

	mu      sync.Mutex
	records []delegatedUsage
}

func (s *usageSpy) Price(provider, model string, u ports.Usage) (cost float64, priced, local bool) {
	return s.tracker.Price(provider, model, u)
}

func (s *usageSpy) Record(ctx context.Context, conv ports.ConversationID, provider, model string, u ports.Usage) error {
	s.mu.Lock()
	s.records = append(s.records, delegatedUsage{conv: conv, provider: provider, model: model, usage: u})
	s.mu.Unlock()
	return s.tracker.Record(ctx, conv, provider, model, u) //nolint:wrapcheck // the tracker's own errors
}

func (s *usageSpy) recorded() []delegatedUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.records)
}

var delegation *delegationWorld

func newDelegationWorld() *delegationWorld {
	return &delegationWorld{models: map[string]*scriptedModel{}, spends: map[string]ports.Usage{}, blocked: make(chan struct{}, 1)}
}

func (w *delegationWorld) model(id string) (*scriptedModel, error) {
	m, ok := w.models[id]
	if !ok {
		return nil, fmt.Errorf("model %q not offered in the scenario", id)
	}
	return m, nil
}

// start assembles the session at the first request: the shared world's
// tools and rules, the delegate tool on them, the conversation.
func (w *delegationWorld) start(ctx context.Context) error {
	if w.manager != nil {
		return nil
	}
	parent, err := w.model(w.parent)
	if err != nil {
		return err
	}
	w.store = memstore.New()
	w.conversations = w.store
	var usage session.Usage
	if w.priced() {
		if w.ledger, err = openStore(ctx, ":memory:"); err != nil {
			return err
		}
		w.tracker, err = cost.NewTracker(w.ledger, w.settings,
			cost.WithClock(func() time.Time { return delegationNow }), cost.WithNotifier(w))
		if err != nil {
			return fmt.Errorf("tracker: %w", err)
		}
		w.usage = &usageSpy{tracker: w.tracker}
		usage, w.conversations = w.usage, w.ledger
	}
	defaults := delegateDefaults()
	var extra []command.Handler
	if w.scratch {
		tools, rules, err := scratchpadTools(w.store, func() time.Time { return delegationNow })
		if err != nil {
			return err
		}
		extra, defaults = tools, append(defaults, rules...)
	}
	p, err := policy.WithDefaults(world.rules, defaults...)
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	if p, err = p.WithContamination(world.contamination); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: world.approver, Journal: world.journal, Timeout: testTimeout})
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	reg := registry.New()
	register := func(h command.Handler) error {
		cmd, err := core.Wrap(h)
		if err != nil {
			return fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		return reg.Register(cmd) //nolint:wrapcheck // the registry's own errors
	}
	for _, name := range world.order {
		if err := register(world.handlers[name]); err != nil {
			return err
		}
	}
	for _, h := range extra {
		if err := register(h); err != nil {
			return err
		}
	}
	delegate, err := newDelegate(reg, delegationModels{w}, usage)
	if err != nil {
		return err
	}
	if err := register(delegate); err != nil {
		return err
	}
	if err := w.conversations.Save(ctx, ports.Conversation{
		ID: delegationConversation, Provider: parent.info.Provider, Model: parent.info.Model.Model,
		Contaminated: world.contaminated, CreatedAt: delegationNow, UpdatedAt: delegationNow,
	}); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	w.manager, err = session.New(session.Deps{
		Store: w.conversations, Models: delegationModels{w}, Tools: reg, System: delegationSystem, Usage: usage,
		Now: func() time.Time { return delegationNow },
		Sink: func(_ ports.ConversationID, e agent.Event) {
			if f, ok := e.(agent.ToolCallFinished); ok {
				w.mu.Lock()
				defer w.mu.Unlock()
				w.finished = append(w.finished, f)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	return nil
}

// ask sends the user's message; stop cancels it once a sub-agent's model
// hangs.
func (w *delegationWorld) ask(ctx context.Context, text string, stop bool) error {
	if err := w.start(ctx); err != nil {
		return err
	}
	done, err := w.manager.Start(ctx, delegationConversation, text)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	w.requested = true
	if stop {
		select {
		case <-w.blocked:
			w.manager.Cancel(delegationConversation)
		case err := <-done:
			w.outcome = err
			return fmt.Errorf("the request ended before any sub-agent worked: %s", outcomeText(err))
		case <-time.After(waitTimeout):
			w.manager.Cancel(delegationConversation)
			return errors.New("no sub-agent ever worked")
		}
	}
	select {
	case w.outcome = <-done:
		return nil
	case <-time.After(waitTimeout):
		w.manager.Cancel(delegationConversation)
		return errors.New("the request did not end")
	}
}

// delegations are the ends of the delegate calls, in order.
func (w *delegationWorld) delegations() []agent.ToolCallFinished {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []agent.ToolCallFinished
	for _, f := range w.finished {
		if f.Name == delegateTool {
			out = append(out, f)
		}
	}
	return out
}

func (w *delegationWorld) assistantRequest(turn int) (ports.Request, error) {
	m, err := w.model(w.parent)
	if err != nil {
		return ports.Request{}, err
	}
	return nthRequest(m.assistant, "the assistant's model", turn)
}

func nthRequest(llm *llmtest.LLM, who string, turn int) (ports.Request, error) {
	reqs := llm.Requests()
	if turn < 1 || turn > len(reqs) {
		return ports.Request{}, fmt.Errorf("%s was called %d times, no turn %d", who, len(reqs), turn)
	}
	return reqs[turn-1], nil
}

// chainText renders a call chain as the scenarios write it:
// "agent > subagent:research".
func chainText(chain []ports.Caller) string {
	links := make([]string, 0, len(chain))
	for _, c := range chain {
		if c.ID == "" || c.ID == string(c.Kind) {
			links = append(links, string(c.Kind))
			continue
		}
		links = append(links, string(c.Kind)+":"+c.ID)
	}
	return strings.Join(links, " > ")
}

// subResults are the results of a tool fed back to the sub-agents' models.
func (w *delegationWorld) subResults(tool string) []ports.ToolResultPart {
	var out []ports.ToolResultPart
	seen := map[string]bool{}
	for _, id := range w.order {
		for _, req := range w.models[id].sub.Requests() {
			calls := map[string]string{}
			for _, m := range req.Messages {
				for _, p := range m.Parts {
					switch p := p.(type) {
					case ports.ToolCallPart:
						calls[p.ID] = p.Name
					case ports.ToolResultPart:
						key := id + "/" + p.CallID
						if calls[p.CallID] == tool && !seen[key] {
							seen[key] = true
							out = append(out, p)
						}
					}
				}
			}
		}
	}
	return out
}

func initDelegation(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		delegation = newDelegationWorld()
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if delegation.ledger != nil {
			_ = delegation.ledger.Close()
		}
		return ctx, nil
	})
	delegationUsageSteps(sc)

	// The models.
	step(sc, `^the models offered are:$`, func(table *godog.Table) error {
		w := delegation
		for _, row := range table.Rows[1:] {
			id, runs := row.Cells[0].Value, row.Cells[1].Value
			provider, model, ok := strings.Cut(id, "/")
			if !ok || (runs != "local" && runs != "remote") {
				return fmt.Errorf("model %q running %q: expected provider/model, local or remote", id, runs)
			}
			w.models[id] = &scriptedModel{
				info:      session.ModelInfo{Model: session.Model{Provider: provider, Model: model}, Local: runs == "local"},
				assistant: llmtest.New(), sub: llmtest.New(), world: w, hangs: map[int]bool{},
			}
			w.order = append(w.order, id)
		}
		return nil
	})
	step(sc, `^the conversation runs on "([^"]+)"$`, func(id string) error {
		if _, err := delegation.model(id); err != nil {
			return err
		}
		delegation.parent = id
		return nil
	})
	step(sc, `^the assistant's model answers in turn:$`, func(table *godog.Table) error {
		m, err := delegation.model(delegation.parent)
		if err != nil {
			return fmt.Errorf("the conversation's model first: %w", err)
		}
		turns, _, err := parseTurns(table)
		if err != nil {
			return err
		}
		m.assistant.Push(turns...)
		return nil
	})
	step(sc, `^the sub-agent's model "([^"]+)" answers in turn:$`, func(id string, table *godog.Table) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		turns, hangs, err := parseTurns(table)
		if err != nil {
			return err
		}
		for turn := range hangs {
			m.hangs[turn] = true
		}
		m.sub.Push(turns...)
		return nil
	})
	step(sc, `^the sub-agent's model "([^"]+)" requests "([^"]+)" at every turn, without ever concluding$`, func(id, tool string) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		for i := range 15 {
			m.sub.Push(llmtest.Calls("", llmtest.Call(fmt.Sprintf("loop-%d", i), tool, `{}`)))
		}
		return nil
	})
	step(sc, `^the sub-agent's model "([^"]+)" takes longer than the default tool timeout to answer$`, func(id string) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		m.slow = true
		return nil
	})
	step(sc, `^the assistant has the scratchpad tools$`, func() { delegation.scratch = true })

	// Actions.
	step(sc, `^the user requests "([^"]*)"$`, func(ctx context.Context, text string) error {
		return delegation.ask(ctx, text, false)
	})
	step(sc, `^the user requests "([^"]*)" then stops the request while the sub-agent works$`, func(ctx context.Context, text string) error {
		return delegation.ask(ctx, text, true)
	})

	// Checks: the delegation and its result.
	step(sc, `^the delegation ends with "([^"]+)"$`, func(word string) error {
		want, err := lookup(statuses, "status", word)
		if err != nil {
			return err
		}
		ends := delegation.delegations()
		if len(ends) != 1 {
			return fmt.Errorf("%d delegation(s) ended, expected 1 (request: %s)", len(ends), outcomeText(delegation.outcome))
		}
		if ends[0].Status != want {
			return fmt.Errorf("delegation %q (%q), expected %q", ends[0].Status, ends[0].Result, want)
		}
		return nil
	})
	step(sc, `^at turn (\d+), the assistant's model receives the following results:$`, func(turn int, table *godog.Table) error {
		req, err := delegation.assistantRequest(turn)
		if err != nil {
			return err
		}
		return expectResults(req, table)
	})
	step(sc, `^at turn (\d+), the sub-agent's model "([^"]+)" receives the following results:$`, func(turn int, id string, table *godog.Table) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		req, err := nthRequest(m.sub, "the sub-agent's model "+id, turn)
		if err != nil {
			return err
		}
		return expectResults(req, table)
	})
	step(sc, `^the result of the delegation reaches the assistant's model as external content$`, func() error {
		m, err := delegation.model(delegation.parent)
		if err != nil {
			return err
		}
		req, ok := m.assistant.LastRequest()
		if !ok {
			return errors.New("the assistant's model was not called")
		}
		calls := map[string]bool{}
		for _, msg := range req.Messages {
			for _, p := range msg.Parts {
				switch p := p.(type) {
				case ports.ToolCallPart:
					calls[p.ID] = p.Name == delegateTool
				case ports.ToolResultPart:
					if calls[p.CallID] {
						if !p.Untrusted {
							return fmt.Errorf("the delegation's result %q reaches the model as trusted content", p.Content)
						}
						return nil
					}
				}
			}
		}
		return errors.New("no result of the delegation reaches the assistant's model")
	})

	// Checks: the sub-agent.
	step(sc, `^no sub-agent model was called$`, func() error {
		for _, id := range delegation.order {
			if n := len(delegation.models[id].sub.Requests()); n != 0 {
				return fmt.Errorf("the sub-agent's model %s was called %d times", id, n)
			}
		}
		return nil
	})
	step(sc, `^the sub-agent runs on "([^"]+)"$`, func(want string) error {
		for _, id := range delegation.order {
			reqs := delegation.models[id].sub.Requests()
			if id != want && len(reqs) > 0 {
				return fmt.Errorf("a sub-agent ran on %s, expected %s", id, want)
			}
			if id == want {
				if len(reqs) == 0 {
					return fmt.Errorf("no sub-agent ran on %s", want)
				}
				if model := delegation.models[id].info.Model.Model; reqs[0].Model != model {
					return fmt.Errorf("the sub-agent asked for the model %q, expected %q", reqs[0].Model, model)
				}
			}
		}
		return nil
	})
	step(sc, `^the sub-agent's model "([^"]+)" receives only the task "([^"]*)"$`, func(id, task string) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		req, err := nthRequest(m.sub, "the sub-agent's model "+id, 1)
		if err != nil {
			return err
		}
		if len(req.Messages) != 1 || req.Messages[0].Role != ports.RoleUser {
			got := make([]string, 0, len(req.Messages))
			for _, msg := range req.Messages {
				got = append(got, roleWords[msg.Role]+": "+render(msg))
			}
			return fmt.Errorf("the sub-agent starts from %q, expected the task alone", got)
		}
		if text := conversation.Text(req.Messages[0]); !strings.Contains(text, task) {
			return fmt.Errorf("the sub-agent's first message %q does not hold the task %q", text, task)
		}
		return nil
	})
	step(sc, `^the sub-agent's model "([^"]+)" is offered only the tools "([^"]+)"$`, func(id, list string) error {
		m, err := delegation.model(id)
		if err != nil {
			return err
		}
		want := strings.Split(list, ", ")
		slices.Sort(want)
		reqs := m.sub.Requests()
		if len(reqs) == 0 {
			return fmt.Errorf("the sub-agent's model %s was not called", id)
		}
		for i, req := range reqs {
			got := make([]string, 0, len(req.Tools))
			for _, t := range req.Tools {
				got = append(got, t.Name)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				return fmt.Errorf("turn %d: the sub-agent is offered %q, expected %q", i+1, got, want)
			}
		}
		return nil
	})
	step(sc, `^the (assistant's model|sub-agent's model "[^"]+") was called (\d+) times?$`, func(who string, n int) error {
		var llm *llmtest.LLM
		if who == "assistant's model" {
			m, err := delegation.model(delegation.parent)
			if err != nil {
				return err
			}
			llm = m.assistant
		} else {
			m, err := delegation.model(strings.TrimSuffix(strings.TrimPrefix(who, `sub-agent's model "`), `"`))
			if err != nil {
				return err
			}
			llm = m.sub
		}
		if got := len(llm.Requests()); got != n {
			return fmt.Errorf("the %s was called %d times, expected %d", who, got, n)
		}
		return nil
	})

	// Checks: the security core.
	step(sc, `^the journal records "([^"]+)" on the user's conversation with the chain "([^"]+)"$`, func(tool, chain string) error {
		var found int
		for _, e := range world.journal.Entries() {
			if e.Tool != tool {
				continue
			}
			found++
			if e.Conversation != delegationConversation || chainText(e.Chain) != chain {
				return fmt.Errorf("journal: %s on %q with the chain %q, expected %q with %q",
					tool, e.Conversation, chainText(e.Chain), delegationConversation, chain)
			}
		}
		if found == 0 {
			return fmt.Errorf("no journal entry for %s", tool)
		}
		return nil
	})
	step(sc, `^a validation is requested for "([^"]+)" on the user's conversation with the chain "([^"]+)"$`, func(tool, chain string) error {
		var seen []string
		for _, req := range world.approver.Requests() {
			if req.Tool == tool && req.Conversation == delegationConversation && chainText(req.Chain) == chain {
				return nil
			}
			seen = append(seen, fmt.Sprintf("%s on %q by %q", req.Tool, req.Conversation, chainText(req.Chain)))
		}
		return fmt.Errorf("validations requested: %q, expected %s on %q by %q", seen, tool, delegationConversation, chain)
	})
	step(sc, `^the user's conversation is (tainted|not tainted)$`, func(ctx context.Context, word string) error {
		if delegation.store == nil {
			return errors.New("no request sent")
		}
		conv, err := delegation.conversations.Load(ctx, delegationConversation)
		if err != nil {
			return fmt.Errorf("store: %w", err)
		}
		if want := word == "tainted"; conv.Contaminated != want {
			return fmt.Errorf("conversation tainted = %v, expected %v", conv.Contaminated, want)
		}
		return nil
	})
	step(sc, `^the user's request is cancelled$`, func() error {
		if !delegation.requested || !errors.Is(delegation.outcome, context.Canceled) {
			return fmt.Errorf("%s, expected a cancellation", outcomeText(delegation.outcome))
		}
		return nil
	})

	// Checks: the scratchpad.
	step(sc, `^the sub-agents read their scratchpad (\d+) times, never finding "([^"]+)" nor "([^"]+)"$`, func(n int, a, b string) error {
		reads := delegation.subResults("scratchpad.read")
		if len(reads) != n {
			return fmt.Errorf("the sub-agents read their scratchpad %d times, expected %d", len(reads), n)
		}
		for i, r := range reads {
			if r.IsError || strings.Contains(r.Content, a) || strings.Contains(r.Content, b) {
				return fmt.Errorf("read %d of the sub-agents' scratchpad: %q (error: %v)", i+1, r.Content, r.IsError)
			}
		}
		return nil
	})
	step(sc, `^the scratchpad of the user's conversation is "([^"]*)"$`, func(ctx context.Context, want string) error {
		if delegation.store == nil {
			return errors.New("no request sent")
		}
		got, err := scratchpadOf(ctx, delegation.store, delegationConversation)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("the conversation's scratchpad is %q, expected %q", got, want)
		}
		return nil
	})
}

// lineCallJSON is a model call of the answer's usage line, as its JSON
// reaches the frontend. provider, model and callId are the wire contract of
// E37-2: the call of a sub-agent names its model and the delegate call.
type lineCallJSON struct {
	InputTokens  int     `json:"inputTokens"`
	OutputTokens int     `json:"outputTokens"`
	Cost         float64 `json:"cost"`
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	CallID       string  `json:"callId"`
}

type lineStateJSON struct {
	Messages []struct {
		Role      string `json:"role"`
		ToolCalls []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"toolCalls"`
		Usage []lineCallJSON `json:"usage"`
	} `json:"messages"`
}

// answerLine reopens the user's conversation and returns the usage line of
// the answer that delegated, with the ids of its delegate calls.
func (w *delegationWorld) answerLine(ctx context.Context) ([]lineCallJSON, map[string]bool, error) {
	if w.manager == nil || !w.priced() {
		return nil, nil, errors.New("no request sent on a priced conversation")
	}
	state, err := wails.NewChatService(w.manager, w.conversations, nil, nil, w.settings).Open(ctx, string(delegationConversation))
	if err != nil {
		return nil, nil, fmt.Errorf("reopening: %w", err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return nil, nil, err
	}
	var opened lineStateJSON
	if err := json.Unmarshal(raw, &opened); err != nil {
		return nil, nil, err
	}
	for _, m := range opened.Messages {
		ids := map[string]bool{}
		for _, c := range m.ToolCalls {
			if c.Name == delegateTool {
				ids[c.ID] = true
			}
		}
		if m.Role == string(ports.RoleAssistant) && len(ids) > 0 {
			return m.Usage, ids, nil
		}
	}
	return nil, nil, errors.New("no answer delegated in the reopened conversation")
}

func lineText(calls []lineCallJSON) string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, fmt.Sprintf("%s/%s for %q: %d → %d, %s", c.Provider, c.Model, c.CallID, c.InputTokens, c.OutputTokens, amount(c.Cost)))
	}
	return strings.Join(out, "; ")
}

func delegationUsageSteps(sc *godog.ScenarioContext) {
	step(sc, `^the price list of the delegation, in euros per million tokens:$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			in, err := strconv.ParseFloat(row.Cells[2].Value, 64)
			if err != nil {
				return err
			}
			out, err := strconv.ParseFloat(row.Cells[3].Value, 64)
			if err != nil {
				return err
			}
			delegation.prices = append(delegation.prices, ports.PriceRule{
				Provider: row.Cells[0].Value, Model: row.Cells[1].Value, InputPerM: in, OutputPerM: out,
			})
		}
		return nil
	})
	step(sc, `^each call to "([^"]+)" uses (\d+) input and (\d+) output tokens$`, func(id string, in, out int) error {
		if _, err := delegation.model(id); err != nil {
			return err
		}
		delegation.spends[id] = ports.Usage{InputTokens: in, OutputTokens: out}
		return nil
	})
	step(sc, `^a monthly budget of ([\d.]+) EUR for the delegation$`, func(limit float64) {
		delegation.budget = &ports.BudgetConfig{MonthlyLimit: limit, Currency: "EUR"}
	})

	step(sc, `^the usage ledger holds, for the user's conversation:$`, func(ctx context.Context, table *godog.Table) error {
		w := delegation
		if w.usage == nil {
			return errors.New("no request sent on a priced conversation")
		}
		calls := map[string]int{}
		for _, r := range w.usage.recorded() {
			if r.conv != delegationConversation {
				return fmt.Errorf("a usage of %s/%s is recorded on the conversation %q, expected %q", r.provider, r.model, r.conv, delegationConversation)
			}
			calls[r.provider+"/"+r.model]++
		}
		rows, err := w.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupConversationModel})
		if err != nil {
			return fmt.Errorf("ledger: %w", err)
		}
		var got, want []string
		for _, r := range rows {
			got = append(got, fmt.Sprintf("%s | %s | %s | %d | %d | %d | %s",
				r.Key, r.Provider, r.Model, calls[r.Provider+"/"+r.Model], r.InputTokens, r.OutputTokens, amount(r.Cost)))
		}
		for _, row := range table.Rows[1:] {
			c := row.Cells
			want = append(want, fmt.Sprintf("%s | %s | %s | %s | %s | %s | %s",
				delegationConversation, c[0].Value, c[1].Value, c[2].Value, c[3].Value, c[4].Value, c[5].Value))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("ledger (conversation | provider | model | calls | input | output | cost):\n%s\nexpected:\n%s",
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})

	step(sc, `^once the conversation is reopened, the answer's usage line holds these calls, in order:$`, func(ctx context.Context, table *godog.Table) error {
		line, delegates, err := delegation.answerLine(ctx)
		if err != nil {
			return err
		}
		if len(line) != len(table.Rows)-1 {
			return fmt.Errorf("the answer's usage line holds %d calls (%s), expected %d", len(line), lineText(line), len(table.Rows)-1)
		}
		for i, row := range table.Rows[1:] {
			c, who, model := line[i], row.Cells[0].Value, row.Cells[1].Value
			in, out, eur := row.Cells[2].Value, row.Cells[3].Value, row.Cells[4].Value
			if strconv.Itoa(c.InputTokens) != in || strconv.Itoa(c.OutputTokens) != out || amount(c.Cost) != eur {
				return fmt.Errorf("call %d of the line: %s, expected %s → %s for %s", i+1, lineText([]lineCallJSON{c}), in, out, eur)
			}
			switch who {
			case "the assistant":
				if c.CallID != "" {
					return fmt.Errorf("call %d of the line is tagged with the call %q, expected the assistant's own", i+1, c.CallID)
				}
			case "the delegation":
				if !delegates[c.CallID] || c.Provider+"/"+c.Model != model {
					return fmt.Errorf("call %d of the line: %s, expected a call of %s tagged with the delegate call", i+1, lineText([]lineCallJSON{c}), model)
				}
			default:
				return fmt.Errorf("call of %q: expected \"the assistant\" or \"the delegation\"", who)
			}
		}
		return nil
	})
	step(sc, `^once the conversation is reopened, the answer's usage line holds (\d+) calls of the sub-agent on "([^"]+)", tagged with the delegation$`, func(ctx context.Context, n int, model string) error {
		line, delegates, err := delegation.answerLine(ctx)
		if err != nil {
			return err
		}
		var found int
		for _, c := range line {
			if delegates[c.CallID] && c.Provider+"/"+c.Model == model {
				found++
			}
		}
		if found != n {
			return fmt.Errorf("the answer's usage line holds %d calls of the sub-agent on %s (%s), expected %d", found, model, lineText(line), n)
		}
		return nil
	})
	step(sc, `^the conversation's total in the header is ([\d.]+) EUR, the sum of the answer's usage line$`, func(ctx context.Context, eur string) error {
		w := delegation
		line, _, err := w.answerLine(ctx)
		if err != nil {
			return err
		}
		var sum float64
		var tokens int
		for _, c := range line {
			sum += c.Cost
			tokens += c.InputTokens + c.OutputTokens
		}
		total, err := wails.NewModelService(w.manager, delegationModels{w}, w.tracker, w.settings).Usage(ctx, string(delegationConversation))
		if err != nil {
			return fmt.Errorf("header: %w", err)
		}
		if amount(total.Cost) != eur || math.Abs(total.Cost-sum) > 1e-9 || total.Tokens != tokens {
			return fmt.Errorf("the header shows %s EUR for %d tokens, the answer's line sums %s EUR for %d tokens, expected %s EUR for both",
				amount(total.Cost), total.Tokens, amount(sum), tokens, eur)
		}
		return nil
	})
	step(sc, `^the costs screen counts ([\d.]+) EUR for the user's conversation, on the models "([^"]+)"$`, func(ctx context.Context, eur, models string) error {
		w := delegation
		if w.tracker == nil {
			return errors.New("no request sent on a priced conversation")
		}
		summary, err := wails.NewCostService(w.tracker, w.conversations, w.settings).Summary(ctx, "")
		if err != nil {
			return fmt.Errorf("costs screen: %w", err)
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		var screen incScreenJSON
		if err := json.Unmarshal(raw, &screen); err != nil {
			return err
		}
		want := strings.Split(models, ", ")
		slices.Sort(want)
		for _, l := range screen.Conversations {
			if l.ID != string(delegationConversation) {
				continue
			}
			got := make([]string, 0, len(l.Models))
			for _, m := range l.Models {
				got = append(got, fmt.Sprintf("%s (%s)", m.Model, m.Provider))
			}
			slices.Sort(got)
			if amount(l.Cost) != eur || !slices.Equal(got, want) {
				return fmt.Errorf("the costs screen counts %s EUR on %q for the conversation, expected %s EUR on %q", amount(l.Cost), got, eur, want)
			}
			return nil
		}
		return fmt.Errorf("the costs screen has no line for the conversation: %+v", screen.Conversations)
	})

	step(sc, `^the monthly budget of the delegation is "([^"]+)" with ([\d.]+) EUR spent of ([\d.]+) EUR$`, func(ctx context.Context, state, spentEUR, limit string) error {
		if delegation.tracker == nil {
			return errors.New("no request sent on a priced conversation")
		}
		b, err := delegation.tracker.Budget(ctx)
		if err != nil {
			return err
		}
		if string(b.State) != state || amount(b.Spent) != spentEUR || amount(b.Limit) != limit {
			return fmt.Errorf("budget %q with %s spent of %s, expected %q with %s of %s", b.State, amount(b.Spent), amount(b.Limit), state, spentEUR, limit)
		}
		return nil
	})
	step(sc, `^one budget alert was sent, for ([\d.]+) EUR spent of ([\d.]+) EUR$`, func(spentEUR, limit string) error {
		delegation.mu.Lock()
		alerts := slices.Clone(delegation.alerts)
		delegation.mu.Unlock()
		if len(alerts) != 1 {
			return fmt.Errorf("%d budget alerts %+v, expected 1", len(alerts), alerts)
		}
		if n := alerts[0]; n.Code != ports.NotifyBudgetExceeded || n.Params["spent"] != spentEUR || n.Params["limit"] != limit {
			return fmt.Errorf("budget alert %+v, expected %s spent of %s", n, spentEUR, limit)
		}
		return nil
	})
}
