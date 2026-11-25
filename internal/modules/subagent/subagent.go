// Package subagent is the core tool delegate (ADR 0053): the agent hands a
// sub-task to a sub-agent, an agent loop of its own that starts from the
// task alone, with a subset of the agent's tools and a model among the
// offered ones, and gets back the sub-agent's final answer as the result.
//
// The sub-agent never escapes the security core: each of its calls goes
// through the same registry, on the user's conversation, with the chain
// "<parent chain> > subagent:<name>". It starts with the conversation's
// taint and passes its own back through the result. It has its own
// scratchpad, in memory, gone when the call ends.
//
// Each model call of the sub-agent is priced and recorded on the user's
// conversation, whatever the outcome, and travels back in the result's
// usage, saved with the conversation (ADR 0054).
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
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/ports"
)

// Name is the tool's name (tool names are "prefix.name").
const Name = "core.delegate"

// Timeout is how long a delegation may run, the user's confirmations of
// the sub-agent's calls included: longer than the default tool timeout.
const Timeout = 10 * time.Minute

// MaxTurns is the sub-agent's own limit of model calls.
const MaxTurns = 10

// WarnUsageNotRecorded is the warning of a delegation whose usage could
// not all be recorded on the ledger (the delegation itself succeeded).
const WarnUsageNotRecorded = "subagent.usage_not_recorded"

// System is the sub-agent's system prompt.
const System = "You are a sub-agent of Kleia, a desktop assistant. You were given one task by the assistant, " +
	"not by the user: carry it out with the tools you have, then answer with your result only, " +
	"complete and self-contained, as the assistant will read nothing else of your work. " +
	"Do not ask questions: if something is missing, say so in your answer."

// never are the tools a sub-agent never gets: itself (no depth beyond
// one) and the question to the user (the sub-agent works on its own).
var never = []string{Name, askuser.Name}

// namePattern is the form of a sub-agent's name, also in the schema.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

const inputSchema = `{
  "type": "object",
  "required": ["name", "task", "tools"],
  "properties": {
    "name": {"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,31}$", "description": "A short lowercase name for the sub-agent (\"research\"), shown to the user when it asks for a validation."},
    "task": {"type": "string", "minLength": 1, "description": "The task, self-contained: the sub-agent does not see this conversation."},
    "tools": {"type": "array", "items": {"type": "string"}, "description": "The names of the tools the sub-agent may use, among yours (never core.delegate nor core.ask_user)."},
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

// Defaults are the tool's default permission level: delegating runs on its
// own, each call of the sub-agent going through its own level.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{{Pattern: Name, Level: ports.LevelAuto}}
}

// Handler is the delegate tool.
type Handler struct {
	tools  agent.Tools
	models Models
	usage  session.Usage
}

// New creates the tool on the agent's tools (read on each call), the
// offered models and the usage tracker that prices and records the
// sub-agent's calls (nil: they are neither priced nor recorded).
func New(tools agent.Tools, models Models, usage session.Usage) *Handler {
	return &Handler{tools: tools, models: models, usage: usage}
}

// Spec implements command.Handler.
func (h *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name,
		Description: "Delegate a self-contained sub-task to a sub-agent with its own context, a subset of your tools " +
			"and optionally another model. The sub-agent's final answer is the result. Use it for a task that " +
			"would fill this conversation with intermediate steps.",
		InputSchema: json.RawMessage(inputSchema),
		Timeout:     Timeout,
	}
}

// Effects implements command.Handler: delegating changes nothing by itself
// (each call of the sub-agent declares its own effects); the result is
// marked external when the sub-agent saw untrusted content.
func (h *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// request is a delegation, its arguments checked.
type request struct {
	name  string
	task  string
	tools map[string]bool
	model session.Model
}

// Prepare implements command.Preparer: an invalid delegation is refused
// before any approval (ADR 0021), when the user set the tool to confirm.
// The arguments are kept as they are.
func (h *Handler) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	if _, err := h.check(ctx, args); err != nil {
		return command.Prepared{}, err
	}
	return command.Prepared{}, nil
}

// Run implements command.Handler. The arguments are checked again (the
// offered models may have changed since the approval), all before any
// model call; the errors are mapped by the Command (cancellation, timeout,
// ErrInvalidArgs, failure).
func (h *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	inv, ok := command.InvocationFrom(ctx)
	if !ok || inv.Conversation == "" || len(inv.Chain) == 0 {
		return command.Output{}, errors.New("delegate: no conversation to delegate from")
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
	sub := &ports.Conversation{ID: inv.Conversation, Contaminated: inv.Contaminated}
	tools := &scoped{
		tools: h.tools, allowed: req.tools, conv: sub,
		chain: append(slices.Clone(inv.Chain), ports.Caller{Kind: ports.CallerSubagent, ID: req.name}),
	}
	a, err := agent.New(llm, tools, agent.Config{Model: req.model.Model, System: System, MaxTurns: MaxTurns})
	if err != nil {
		return command.Output{}, fmt.Errorf("delegate: %w", err)
	}
	// The sub-agent's own scratchpad: created here, dropped on return,
	// whatever the outcome.
	sendErr := a.Send(ports.WithScratchpadStore(ctx, &pad{}), sub, req.task)
	// The calls made are priced and recorded at once, whatever the outcome:
	// the budget counts them before the parent's next call.
	usage, recErr := h.record(ctx, inv.Conversation, req.model, sub.Messages)
	if sendErr != nil {
		return command.Output{Usage: usage}, errors.Join(failure(sendErr), recErr)
	}
	text := ""
	if n := len(sub.Messages); n > 0 && sub.Messages[n-1].Role == ports.RoleAssistant {
		text = strings.TrimSpace(conversation.Text(sub.Messages[n-1]))
	}
	if text == "" {
		return command.Output{Usage: usage}, errors.Join(errors.New("delegate: the sub-agent gave no answer"), recErr)
	}
	out := command.Output{Text: text, External: sub.Contaminated || tools.sawUntrusted, Usage: usage}
	if recErr != nil {
		out.Warnings = []string{WarnUsageNotRecorded}
	}
	return out, nil
}

// record prices each model call of the sub-agent on its model and records
// it on the user's conversation, even once the call is cancelled. The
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

// failure is the error of a sub-agent that did not answer: its code
// first, so the model reads it.
func failure(err error) error {
	switch {
	case errors.Is(err, agent.ErrTurnLimit):
		return fmt.Errorf("%s: %w", errcode.AgentTurnLimit, err)
	case errors.Is(err, agent.ErrModel):
		return fmt.Errorf("%s: %w", errcode.ModelFailed, err)
	default:
		return fmt.Errorf("delegate: %w", err)
	}
}

// check reads the arguments and refuses, with ErrInvalidArgs, a blank task,
// a tool the agent lacks or never delegates, an unknown model, or a remote
// model from a conversation on a local one.
func (h *Handler) check(ctx context.Context, args json.RawMessage) (request, error) {
	var in struct {
		Name  string   `json:"name"`
		Task  string   `json:"task"`
		Tools []string `json:"tools"`
		Model string   `json:"model"`
	}
	if err := json.Unmarshal(args, &in); err != nil || !namePattern.MatchString(in.Name) {
		return request{}, fmt.Errorf("delegate: %w", command.ErrInvalidArgs)
	}
	if strings.TrimSpace(in.Task) == "" {
		return request{}, fmt.Errorf("delegate: the task is empty: %w", command.ErrInvalidArgs)
	}
	tools, err := h.subset(in.Tools)
	if err != nil {
		return request{}, err
	}
	model, err := h.model(ctx, in.Model)
	if err != nil {
		return request{}, err
	}
	return request{name: in.Name, task: in.Task, tools: tools, model: model}, nil
}

// subset checks the listed tools against the agent's own.
func (h *Handler) subset(names []string) (map[string]bool, error) {
	own := map[string]bool{}
	for _, t := range h.tools.Tools() {
		own[t.Name] = true
	}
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
