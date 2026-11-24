package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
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

func (m *scriptedModel) Capabilities() ports.Capabilities {
	return ports.Capabilities{Tools: true, ContextWindow: 200_000}
}

// Complete routes the request to the assistant's script or the sub-agents'.
func (m *scriptedModel) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	if req.System == delegationSystem {
		return m.assistant.Complete(ctx, req) //nolint:wrapcheck // the double's own errors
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
	return events, err //nolint:wrapcheck // the double's own errors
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

	mu       sync.Mutex
	finished []agent.ToolCallFinished
}

var delegation *delegationWorld

func newDelegationWorld() *delegationWorld {
	return &delegationWorld{models: map[string]*scriptedModel{}, blocked: make(chan struct{}, 1)}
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
	delegate, err := newDelegate(reg, delegationModels{w})
	if err != nil {
		return err
	}
	if err := register(delegate); err != nil {
		return err
	}
	if err := w.store.Save(ctx, ports.Conversation{
		ID: delegationConversation, Provider: parent.info.Provider, Model: parent.info.Model.Model,
		Contaminated: world.contaminated, CreatedAt: delegationNow, UpdatedAt: delegationNow,
	}); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	w.manager, err = session.New(session.Deps{
		Store: w.store, Models: delegationModels{w}, Tools: reg, System: delegationSystem,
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
		conv, err := delegation.store.Load(ctx, delegationConversation)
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
