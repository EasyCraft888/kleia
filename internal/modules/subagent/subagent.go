// Package subagent holds the core tools of the sub-agents (ADR 0059, ADR
// 0061): core.delegate starts a sub-agent in the background, an agent loop
// of its own that starts from the task alone, with a subset of the agent's
// tools and a model among the offered ones, and returns at once;
// core.subagent_wait reads the answers of the sub-agents once they ended;
// core.subagent_stop stops one. At most the number of the settings work at
// once in a conversation. A sub-agent lives in the scope of the user's
// message (ports.TurnScope): one still working when the message ends is
// stopped.
//
// A sub-agent never escapes the security core: each of its calls goes
// through the same registry, on the user's conversation, with the chain
// "<parent chain> > subagent:<name>" and the delegate call's id. It starts
// with the conversation's taint at the time of the delegation; its answer
// taints the conversation through the wait that reads it. It has its own
// scratchpad, in memory, gone with it.
//
// Each model call of the sub-agent is priced and recorded on the user's
// conversation once it ended, whatever the outcome, and written back on its
// delegate call before the conversation is saved (ADR 0060, ADR 0061).
//
// The assistant may start an agent of the catalog by name (E39-1, ADR
// 0063) rather than list the tools itself: an agent profile gives the
// sub-agent its instructions, after System, its tools (those the assistant
// has now) and the model it prefers. Kleia ships the standard agents of
// agents/*.md (Standard); the delegate tool's description lists the
// catalog's agents that can be started.
package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/ports"
)

// The tools' names (tool names are "prefix.name").
const (
	Name     = "core.delegate"
	WaitName = "core.subagent_wait"
	StopName = "core.subagent_stop"
)

// Timeout is how long a sub-agent may work, the user's confirmations of its
// calls included, and how long a wait may last.
const Timeout = 10 * time.Minute

// MaxTurns is the sub-agent's own limit of model calls.
const MaxTurns = 10

// WarnUsageNotRecorded is the warning of a wait returning a sub-agent whose
// usage could not all be recorded on the ledger.
const WarnUsageNotRecorded = "subagent.usage_not_recorded"

// The states of a sub-agent, in the data of its delegate call.
const (
	StateRunning = "running"
	StateDone    = "done"
	StateFailed  = "failed"
	StateStopped = "stopped"
)

// System is the sub-agent's system prompt.
const System = "You are a sub-agent of Kleia, a desktop assistant. You were given one task by the assistant, " +
	"not by the user: carry it out with the tools you have, then answer with your result only, " +
	"complete and self-contained, as the assistant will read nothing else of your work. " +
	"Do not ask questions: if something is missing, say so in your answer. " +
	"You cannot save memories: if part of your result deserves to be remembered beyond this conversation, " +
	"say so in your answer, and the assistant decides."

// never are the tools a sub-agent never gets: the sub-agent tools (no depth
// beyond one), the question to the user (the sub-agent works on its own)
// and the saving of a memory (writes that outlive the conversation stay
// with the assistant).
var never = []string{Name, WaitName, StopName, askuser.Name, memory.SaveName}

// namePattern is the form of a sub-agent's name, also in the schemas.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

const inputSchema = `{
  "type": "object",
  "required": ["name", "task"],
  "properties": {
    "name": {"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,31}$", "description": "A short lowercase name for the sub-agent (\"research\"), unique among the sub-agents of this conversation: you wait for it or stop it by this name, and the user sees it when it asks for a validation."},
    "task": {"type": "string", "minLength": 1, "description": "The task, self-contained: the sub-agent does not see this conversation."},
    "agent": {"type": "string", "description": "Optional: the name of an agent of the catalog listed in this tool's description. The sub-agent then works under that agent's instructions and with its tools: do not give tools."},
    "tools": {"type": "array", "items": {"type": "string"}, "description": "Required without an agent: the names of the tools the sub-agent may use, among yours (never core.delegate, core.subagent_wait, core.subagent_stop, core.ask_user nor memory.save)."},
    "model": {"type": "string", "description": "Optional \"<provider>/<model>\" among the offered models; this conversation's model otherwise."}
  },
  "additionalProperties": false
}`

// Models are the offered models (session.Models satisfies it).
type Models interface {
	// Available lists the offered models.
	Available() []session.ModelInfo
	// Discover asks the provider what the model can do, when it has to be
	// asked (a model of an OpenAI-compatible server not used yet).
	Discover(ctx context.Context, model session.Model)
	// LLM returns the port of a provider, ready to serve the model.
	LLM(provider, model string) (ports.LLM, error)
}

// Defaults are the tools' default permission level: delegating, waiting and
// stopping run on their own, each call of a sub-agent going through its own
// level.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: Name, Level: ports.LevelAuto},
		{Pattern: WaitName, Level: ports.LevelAuto},
		{Pattern: StopName, Level: ports.LevelAuto},
	}
}

// errNoMessage: a delegation outside a message, or once it ended, fails
// closed.
var errNoMessage = errors.New("delegate: no message for a sub-agent to work in")

// Handler is the delegate tool; Handlers gives it with the wait and stop
// tools, over the same running sub-agents.
type Handler struct {
	tools       agent.Tools
	models      Models
	usage       session.Usage
	sink        agent.Sink
	maxParallel func() int
	catalog     Catalog
	reg         *registry
	lifetime    time.Duration
}

// New creates the sub-agent tools on the agent's tools (read on each call),
// the offered models, the usage tracker that prices and records the
// sub-agents' calls (nil: they are neither priced nor recorded), the sink
// told the end of each sub-agent (nil: no one) and the number of
// sub-agents at once in a conversation, read at each delegation (nil or
// out of range: the default, at most ports.MaxSubAgentsParallel) and the
// catalog of agents it starts by name (nil: none).
func New(tools agent.Tools, models Models, usage session.Usage, sink agent.Sink, maxParallel func() int, catalog Catalog) *Handler {
	return &Handler{
		tools: tools, models: models, usage: usage, sink: sink, maxParallel: maxParallel,
		catalog: catalog, reg: newRegistry(), lifetime: Timeout,
	}
}

// Handlers are the three tools: delegate, wait and stop.
func (h *Handler) Handlers() []command.Handler {
	return []command.Handler{h, &waitHandler{h: h}, &stopHandler{h: h}}
}

// Cancel is the user's cancel of the sub-agent a delegate call started
// (E37-4), without waiting for its end: it ends with
// subagent.cancelled_by_user, which the next wait reports. False when no
// such sub-agent is working (unknown call, already ended or stopping).
func (h *Handler) Cancel(conv ports.ConversationID, callID string) bool {
	r, ok := h.reg.byCall(conv, callID)
	if !ok {
		return false
	}
	return h.reg.stop(r, errcode.SubagentCancelledByUser)
}

// limit is the number of sub-agents at once.
func (h *Handler) limit() int {
	if h.maxParallel == nil {
		return ports.DefaultSubAgentsParallel
	}
	n := h.maxParallel()
	if n < 1 {
		return ports.DefaultSubAgentsParallel
	}
	return min(n, ports.MaxSubAgentsParallel)
}

// description is what the delegate tool does, before the catalog.
const description = "Start a sub-agent in the background on a self-contained sub-task, with its own context, " +
	"a subset of your tools (or those of an agent of the catalog) and optionally another model. It returns at once: keep working, then read " +
	"its answer with core.subagent_wait, or stop it with core.subagent_stop. Use it for a task that would " +
	"fill this conversation with intermediate steps, or to run independent tasks side by side; only a few " +
	"sub-agents work at once in a conversation. Wait for or stop every sub-agent before you answer: one " +
	"still working when your answer ends is stopped. A sub-agent cannot save a memory: if its answer must " +
	"be kept beyond this conversation, save it yourself with memory.save, at most one memory per " +
	"conversation and only if needed."

// Spec implements command.Handler. The call returns at once: the default
// tool timeout applies.
func (h *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name, Description: h.Describe(), InputSchema: json.RawMessage(inputSchema),
		Activity: &command.Activity{Object: "name"},
	}
}

// Describe implements command.Describer: read at each tool listing, the
// description lists the catalog's agents turned on that have a tool left
// (an agent with none cannot be started).
func (h *Handler) Describe() string { return description + h.agentsSection() }

// agentsSection lists the agents that can be started, with their
// description; empty without one.
func (h *Handler) agentsSection() string {
	if h.catalog == nil {
		return ""
	}
	// The description has no conversation: the user's rules alone. A
	// delegation still checks the tools the conversation offers.
	own := h.own(context.Background())
	var b strings.Builder
	for _, p := range h.catalog.Agents() {
		if len(profileTools(p, own)) > 0 {
			b.WriteString("\n- " + p.Name + ": " + p.Description)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\nAgents you can start with \"agent\", each with its instructions and tools:" + b.String()
}

// offerer lists the names of the tools offered without reading their
// specifications (registry.Registry): the delegate's own description reads
// them, and must not read itself.
type offerer interface {
	Offered(ctx context.Context, conv ports.ConversationID) []string
}

// own are the names of the agent's tools now, those offered in the
// conversation of the delegate call (ADR 0069): a sub-agent never gets a
// tool forbidden there, and each of its calls runs under the same rules.
func (h *Handler) own(ctx context.Context) map[string]bool {
	var conv ports.ConversationID
	if inv, ok := command.InvocationFrom(ctx); ok {
		conv = inv.Conversation
	}
	own := map[string]bool{}
	if o, ok := h.tools.(offerer); ok {
		for _, name := range o.Offered(ctx, conv) {
			own[name] = true
		}
		return own
	}
	for _, t := range h.tools.Tools(ctx, conv) {
		own[t.Name] = true
	}
	return own
}

// profileTools are the tools of a profile the agent has now, never one a
// sub-agent never gets.
func profileTools(p agentprofile.Profile, own map[string]bool) map[string]bool {
	allowed := map[string]bool{}
	for _, t := range p.Tools {
		if own[t] && !slices.Contains(never, t) {
			allowed[t] = true
		}
	}
	return allowed
}

// Effects implements command.Handler: delegating changes nothing by itself
// (each call of the sub-agent declares its own effects) and its result
// holds no content of the sub-agent.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// request is a delegation, its arguments checked.
type request struct {
	name   string
	task   string
	agent  string // the profile started, if any
	system string
	tools  map[string]bool
	model  session.Model
}

// modelID is a resolved model as the interface shows it: "provider/model".
func modelID(m session.Model) string { return m.Provider + "/" + m.Model }

// Prepare implements command.Preparer: an invalid delegation, a name in
// use or a delegation over the number at once is refused before any
// approval (ADR 0021), when the user set the tool to confirm. The
// arguments are kept as they are.
func (h *Handler) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	req, err := h.check(ctx, args)
	if err != nil {
		return command.Prepared{}, err
	}
	if inv, ok := command.InvocationFrom(ctx); ok {
		if err := h.reg.admit(inv.Conversation, req.name, h.limit()); err != nil {
			return command.Prepared{}, err
		}
	}
	return command.Prepared{}, nil
}

// Run implements command.Handler. The arguments are checked again (the
// offered models may have changed since the approval) and the sub-agent is
// admitted atomically, all before any model call; it then works in the
// scope of the message and the call returns at once.
func (h *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" || len(inv.Chain) == 0 || inv.CallID == "" {
		return command.Output{}, errors.New("delegate: no conversation to delegate from")
	}
	scope, ok := ports.TurnScopeFrom(ctx)
	if !ok {
		return command.Output{}, errNoMessage
	}
	req, err := h.check(ctx, args)
	if err != nil {
		return command.Output{}, err
	}
	// What the model can do (tools above all) is known before the call.
	h.models.Discover(ctx, req.model)
	llm, err := h.models.LLM(req.model.Provider, req.model.Model)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", errcode.ModelNotConfigured, err)
	}
	r, err := h.reg.start(inv.Conversation, req.name, inv.CallID, h.limit())
	if err != nil {
		return command.Output{}, err
	}
	if !scope.Go(ctx, inv.CallID, func(fctx context.Context) ports.LateResult {
		return h.work(fctx, inv, req, llm, r)
	}) {
		h.reg.remove(inv.Conversation, r)
		return command.Output{}, errNoMessage
	}
	data, err := json.Marshal(stateData{Name: req.name, State: StateRunning, Model: modelID(req.model), Agent: req.agent})
	if err != nil {
		return command.Output{}, fmt.Errorf("delegate: %w", err)
	}
	return command.Output{Text: "sub-agent " + req.name + " started", Data: data}, nil
}

// stateData is the data of a delegate call: the sub-agent's state, and why
// it did not succeed.
type stateData struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Code  string `json:"code,omitempty"`
	// Model is the resolved model the sub-agent runs on, "provider/model"
	// (E37-4).
	Model string `json:"model,omitempty"`
	// Agent is the profile the sub-agent was started from (E39-1).
	Agent string `json:"agent,omitempty"`
}

// work runs the sub-agent until it ends, tells its end, keeps it readable
// by the wait until the message ends, then leaves its usage and final state
// for its delegate call.
func (h *Handler) work(fctx context.Context, inv command.Invocation, req request, llm ports.LLM, r *running) ports.LateResult {
	rctx, cancel := context.WithTimeout(fctx, h.lifetime)
	defer cancel()
	unstop := context.AfterFunc(r.stopCtx, cancel)
	defer unstop()
	end := h.run(rctx, inv, req, llm)
	if rctx.Err() != nil && end.state != StateDone {
		end.state, end.status, end.text = StateStopped, command.StatusCancelled, ""
		switch code := h.reg.stopCodeOf(r); {
		case code != "":
			end.code = code
		case fctx.Err() != nil:
			end.code = errcode.SubagentStoppedAnswerEnded
		default:
			end.status, end.code = command.StatusTimeout, errcode.ToolTimeout
		}
	}
	if h.sink != nil {
		h.sink(inv.Conversation, agent.SubAgentEnded{
			CallID: r.callID, Name: r.name, Status: end.status, Code: end.code,
			Result: end.text, Untrusted: end.untrusted, Usage: end.usage,
		})
	}
	h.reg.finish(r, end)
	<-fctx.Done()
	h.reg.remove(inv.Conversation, r)
	data, _ := json.Marshal(stateData{Name: r.name, State: end.state, Code: string(end.code), Model: modelID(req.model), Agent: req.agent}) //nolint:errchkjson // plain strings
	return ports.LateResult{Usage: end.usage, Data: data}
}

// run is the sub-agent's loop, from its task to its answer, and the
// recording of its calls, whatever the outcome.
func (h *Handler) run(ctx context.Context, inv command.Invocation, req request, llm ports.LLM) ending {
	sub := &ports.Conversation{ID: inv.Conversation, Contaminated: inv.Contaminated}
	tools := &scoped{
		tools: h.tools, allowed: req.tools, conv: sub, callID: inv.CallID,
		chain: append(slices.Clone(inv.Chain), ports.Caller{Kind: ports.CallerSubagent, ID: req.name}),
	}
	if h.sink != nil {
		tools.step = func(tool string) {
			h.sink(inv.Conversation, agent.SubAgentStep{CallID: inv.CallID, Name: req.name, Tool: tool})
		}
	}
	end := ending{state: StateFailed, status: command.StatusFailed}
	a, err := agent.New(llm, tools, agent.Config{Model: req.model.Model, System: req.system, MaxTurns: MaxTurns})
	if err != nil {
		end.code = errcode.ToolFailed
		return end
	}
	// The sub-agent's own scratchpad: created here, dropped on return,
	// whatever the outcome.
	sendErr := a.Send(ports.WithScratchpadStore(ctx, &pad{}), sub, req.task)
	// The calls made are priced and recorded at once, whatever the outcome:
	// the budget counts them before the parent's next call.
	var recErr error
	end.usage, recErr = h.record(ctx, inv.Conversation, req.model, sub.Messages)
	end.unrecorded = recErr != nil
	if sendErr != nil {
		end.code = failure(sendErr)
		return end
	}
	text := ""
	if n := len(sub.Messages); n > 0 && sub.Messages[n-1].Role == ports.RoleAssistant {
		text = strings.TrimSpace(conversation.Text(sub.Messages[n-1]))
	}
	if text == "" {
		end.code = errcode.ToolFailed
		return end
	}
	end.state, end.status, end.text = StateDone, command.StatusSuccess, text
	end.untrusted = sub.Contaminated || tools.untrusted()
	return end
}

// ending is how a sub-agent ended.
type ending struct {
	state      string
	status     command.Status
	code       errcode.Code
	text       string
	untrusted  bool
	usage      []ports.MessageUsage
	unrecorded bool // part of the usage could not be recorded
}

// record prices each model call of the sub-agent on its model and records
// it on the user's conversation, even once the sub-agent is stopped. The
// calls are returned priced; the first failure to record stops the
// recording, not the pricing.
func (h *Handler) record(ctx context.Context, conv ports.ConversationID, model session.Model, msgs []ports.Message) ([]ports.MessageUsage, error) {
	if h.usage == nil {
		return nil, nil
	}
	var out []ports.MessageUsage
	var recErr error
	for _, m := range msgs {
		u := m.Usage
		if m.Role != ports.RoleAssistant || u == nil {
			continue
		}
		call := ports.Usage{
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			Cost: u.Cost, Reported: u.Reported,
		}
		priced := *u
		priced.Provider, priced.Model = model.Provider, model.Model
		priced.Cost, priced.Priced, priced.Local = h.usage.Price(model.Provider, model.Model, call)
		out = append(out, priced)
		if recErr == nil {
			if err := h.usage.Record(context.WithoutCancel(ctx), conv, model.Provider, model.Model, call); err != nil {
				recErr = fmt.Errorf("delegate: usage not recorded: %w", err)
			}
		}
	}
	return out, recErr
}

// failure is the code of a sub-agent that did not answer.
func failure(err error) errcode.Code {
	switch {
	case errors.Is(err, agent.ErrTurnLimit):
		return errcode.AgentTurnLimit
	case errors.Is(err, agent.ErrModel):
		return errcode.ModelFailed
	default:
		return errcode.ToolFailed
	}
}

// check reads the arguments and refuses, with ErrInvalidArgs, a blank task,
// an agent given its tools as well or no tools without an agent, a tool the
// agent lacks or never delegates, an unknown model, or a remote model from
// a conversation on a local one; an agent outside the catalog, or with none
// of its tools left, is refused with its own code.
func (h *Handler) check(ctx context.Context, args json.RawMessage) (request, error) {
	var in struct {
		Name  string   `json:"name"`
		Task  string   `json:"task"`
		Agent string   `json:"agent"`
		Tools []string `json:"tools"`
		Model string   `json:"model"`
	}
	if err := json.Unmarshal(args, &in); err != nil || !namePattern.MatchString(in.Name) {
		return request{}, fmt.Errorf("delegate: %w", command.ErrInvalidArgs)
	}
	if strings.TrimSpace(in.Task) == "" {
		return request{}, fmt.Errorf("delegate: the task is empty: %w", command.ErrInvalidArgs)
	}
	if in.Agent != "" {
		return h.checkAgent(ctx, in.Name, in.Task, in.Agent, in.Tools, in.Model)
	}
	if in.Tools == nil {
		return request{}, fmt.Errorf("delegate: give the sub-agent its tools, or an agent: %w", command.ErrInvalidArgs)
	}
	tools, err := h.subset(ctx, in.Tools)
	if err != nil {
		return request{}, err
	}
	model, err := h.model(ctx, in.Model)
	if err != nil {
		return request{}, err
	}
	return request{name: in.Name, task: in.Task, system: System, tools: tools, model: model}, nil
}

// checkAgent resolves a delegation to an agent of the catalog: its tools
// the agent has now, its instructions after System, and its model unless
// one is named (a profile's model is a preference: one not offered, or
// remote from a local conversation, gives the conversation's model).
func (h *Handler) checkAgent(ctx context.Context, name, task, agentName string, tools []string, modelArg string) (request, error) {
	if tools != nil {
		return request{}, fmt.Errorf("delegate: the agent %s owns its tools, do not give any: %w", agentName, command.ErrInvalidArgs)
	}
	if h.catalog == nil {
		return request{}, unknownAgent(agentName)
	}
	p, err := h.catalog.Agent(agentName)
	if err != nil {
		return request{}, fmt.Errorf("delegate: %w", err)
	}
	allowed := profileTools(p, h.own(ctx))
	if len(allowed) == 0 {
		return request{}, fmt.Errorf("%w: none of the tools of %s is available",
			errcode.New(errcode.SubagentAgentUnavailable, "agent", agentName), agentName)
	}
	model, err := h.model(ctx, modelArg)
	if err != nil {
		return request{}, err
	}
	if modelArg == "" && p.Model != "" {
		if preferred, err := h.model(ctx, p.Model); err == nil {
			model = preferred
		}
	}
	return request{
		name: name, task: task, agent: p.Name, system: System + "\n\n" + p.Prompt,
		tools: allowed, model: model,
	}, nil
}

// subset checks the listed tools against the agent's own.
func (h *Handler) subset(ctx context.Context, names []string) (map[string]bool, error) {
	own := h.own(ctx)
	allowed := make(map[string]bool, len(names))
	for _, n := range names {
		if slices.Contains(never, n) {
			return nil, fmt.Errorf("delegate: %s cannot be given to a sub-agent: %w", n, command.ErrInvalidArgs)
		}
		if !own[n] {
			return nil, fmt.Errorf("delegate: %s is not one of your tools: %w", n, command.ErrInvalidArgs)
		}
		allowed[n] = true
	}
	return allowed, nil
}

// model resolves the sub-agent's model: the conversation's without one,
// otherwise an offered model, a local one only from a conversation on a
// local model (a model no longer offered counts as local).
func (h *Handler) model(ctx context.Context, id string) (session.Model, error) {
	parent, ok := session.ModelFrom(ctx)
	if !ok {
		return session.Model{}, errors.New("delegate: the conversation's model is unknown")
	}
	if id == "" {
		return parent, nil
	}
	available := h.models.Available()
	local := true
	ids := make([]string, 0, len(available))
	var target *session.ModelInfo
	for i, m := range available {
		ids = append(ids, m.Provider+"/"+m.Model.Model)
		if m.Model == parent {
			local = m.Local
		}
		if ids[i] == id {
			target = &available[i]
		}
	}
	if target == nil {
		return session.Model{}, fmt.Errorf("delegate: unknown model %s, offered: %s: %w",
			id, strings.Join(ids, ", "), command.ErrInvalidArgs)
	}
	if local && !target.Local {
		return session.Model{}, fmt.Errorf("delegate: this conversation runs on a local model, %s is remote: "+
			"choose a local model: %w", id, command.ErrInvalidArgs)
	}
	return target.Model, nil
}
