package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/skill"
	"github.com/easycraft/kleia/internal/domain/summary"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Tools is the access to the tools: the core's registry, each execution of
// which goes through a Command. Tools lists those offered to the model of
// the conversation conv: none forbidden there (ADR 0069).
type Tools interface {
	Tools(ctx context.Context, conv ports.ConversationID) []ports.ToolSpec
	Execute(ctx context.Context, inv command.Invocation, call ports.ToolCall) (command.Result, error)
	// Describe tells whether Kleia knows the tool and the object of a call
	// with these arguments, as it reads in the thread (F1-8).
	Describe(name string, arguments json.RawMessage) (object string, known bool)
}

// DefaultMaxTurns is the maximum number of model calls per user message,
// if Config sets none.
const DefaultMaxTurns = 20

// ErrTurnLimit is returned when the loop reaches the turn limit without a
// final answer from the model.
var ErrTurnLimit = errors.New("turn limit reached")

// ErrModel is attached to the errors returned by the model provider (call or
// stream failure), so the interface can tell them apart.
var ErrModel = errors.New("agent: model failure")

// modelError wraps a provider error with ErrModel.
type modelError struct {
	op  string
	err error
}

func (e *modelError) Error() string   { return "agent: " + e.op + ": " + e.err.Error() }
func (e *modelError) Unwrap() []error { return []error{ErrModel, e.err} }

// TurnLimitError states the limit reached.
type TurnLimitError struct {
	Max int
}

func (e *TurnLimitError) Error() string {
	return fmt.Sprintf("agent: %d turns without a final answer from the model, the request was interrupted to avoid an infinite loop", e.Max)
}

// Is ties the error to ErrTurnLimit.
func (e *TurnLimitError) Is(target error) bool { return target == ErrTurnLimit }

// Config configures the agent loop.
type Config struct {
	Model       string
	System      string
	MaxTokens   int
	Temperature *float64
	MaxTurns    int // model calls per message; zero: DefaultMaxTurns
	// SkillTokens estimates the tokens of the skill index in System (E18-9).
	SkillTokens int
}

// Agent runs the agent loop. One Agent serves several conversations; a
// conversation must receive only one Send at a time.
type Agent struct {
	llm    ports.LLM
	tools  Tools
	cfg    Config
	hub    *Hub
	sum    *summary.Summarizer
	blobs  Blobs
	images *ImageCache
	limits ports.AttachmentLimits
	// extractor reads the text of the PDFs a model does not read natively.
	extractor ports.TextExtractor
	now       func() time.Time
}

// Option configures an Agent at creation.
type Option func(*Agent)

// WithSummarizer summarises the old messages of long conversations before
// each model call.
func WithSummarizer(s *summary.Summarizer) Option {
	return func(a *Agent) { a.sum = s }
}

// WithHub broadcasts the loop's events through the Hub.
func WithHub(h *Hub) Option {
	return func(a *Agent) { a.hub = h }
}

// New creates an agent. tools may be nil: the model then receives no
// tool.
func New(llm ports.LLM, tools Tools, cfg Config, opts ...Option) (*Agent, error) {
	if llm == nil {
		return nil, errors.New("agent: LLM missing")
	}
	if cfg.MaxTurns <= 0 {
		cfg.MaxTurns = DefaultMaxTurns
	}
	a := &Agent{llm: llm, tools: tools, cfg: cfg, now: time.Now}
	for _, o := range opts {
		o(a)
	}
	return a, nil
}

// Send adds the user's message to the conversation and runs the loop until
// the model's answer, which is added to the history too.
// attachments are the parts the user joined to the message (ImagePart,
// AttachmentPart), in the order the user attached them: one the model cannot
// read refuses the message with errcode.AttachmentUnsupportedByModel, more
// images than the model takes in one request with
// errcode.AttachmentTooManyImages or errcode.AttachmentImagesTooLarge (the
// new message alone; earlier images over the limits are left out of the
// request, with an errcode.AttachmentImagesTrimmed notice), and
// one Kleia cannot give the model with errcode.AttachmentKindNotSupported,
// errcode.AttachmentNotFound, errcode.AttachmentImageTooLarge or
// errcode.AttachmentImageUnreadable, before it is added. A text over the
// text budget the user chose nothing for is refused with
// errcode.AttachmentOverBudget. A message with attachments may have no
// text.
//
// Cancelling ctx interrupts the model call or the tool in progress; Send
// then returns an error tied to context.Canceled. Beyond Config.MaxTurns
// model calls, Send returns a TurnLimitError.
func (a *Agent) Send(ctx context.Context, conv *ports.Conversation, text string, attachments ...ports.Part) error {
	return a.SendParts(ctx, conv, text, attachments)
}

// SendParts is Send with its attachments and the tool calls the user asked
// for (a skill invoked from the composer, E18-8). The calls run through the
// tools, the user as the caller, right after the user's message and before
// the model is called; each call and its result join the history like a
// call of the model, so every provider reads the same messages.
func (a *Agent) SendParts(ctx context.Context, conv *ports.Conversation, text string, attachments []ports.Part, preload ...ports.ToolCall) error {
	if conv == nil {
		return errors.New("agent: conversation missing")
	}
	// The caps per user message (audit K-25) count from here; a sub-agent
	// keeps its parent's.
	ctx = ports.WithMessageBudget(ctx)
	var usage ports.Usage
	res := newResolver(a.blobs, a.llm.Capabilities(), a.cfg.Model, a.images, a.limits, a.extractor)
	err := a.accept(ctx, conv, conversation.UserMessage(text, attachments...), preload, res)
	if err == nil {
		err = a.turns(ctx, conv, res, &usage)
	}
	a.hub.emit(conv.ID, Finished{Usage: usage, Err: err})
	return err
}

// Resume runs the loop again on the history as it stands (ADR 0089): the
// turn that failed goes on from its last message, a user message or tool
// results, with a fresh budget of model calls and of tools per message. The
// failure marker must have been removed. A history whose last message the
// model reads is the assistant's (a final answer, calls without results) is
// refused with errcode.AgentNotResumable, never repaired.
func (a *Agent) Resume(ctx context.Context, history *ports.Conversation) error {
	if history == nil {
		return errors.New("agent: conversation missing")
	}
	var usage ports.Usage
	err := fmt.Errorf("agent: %w", errcode.New(errcode.AgentNotResumable))
	// session.Manager checks it before the run; checked again as a defence.
	if conversation.Resumable(*history) {
		// A resume is a user action, like a message: the caps start afresh.
		ctx = ports.WithMessageBudget(ctx)
		resolver := newResolver(a.blobs, a.llm.Capabilities(), a.cfg.Model, a.images, a.limits, a.extractor)
		err = a.turns(ctx, history, resolver, &usage)
	}
	// Refused or run, the request ends: the interface stops waiting.
	a.hub.emit(history.ID, Finished{Usage: usage, Err: err})
	return err
}

// accept checks the user's message, adds it to the history and runs the
// calls the user asked for with it.
func (a *Agent) accept(ctx context.Context, conv *ports.Conversation, msg ports.Message, preload []ports.ToolCall, res *resolver) error {
	// The capabilities on the metadata first, then the bytes: a refused
	// message is not added.
	caps := a.llm.Capabilities()
	if err := checkParts(msg.Parts, caps, a.cfg.Model); err != nil {
		return err
	}
	settled, err := res.settle(ctx, msg.Parts)
	if err != nil {
		return err
	}
	msg.Parts = settled
	resolved, err := res.parts(ctx, msg.Parts)
	if err != nil {
		return err
	}
	if err := checkNewImages(resolved, caps, a.cfg.Model); err != nil {
		return err
	}
	conversation.Append(conv, msg, a.now())
	if len(preload) > 0 {
		parts := make([]ports.Part, 0, len(preload))
		for _, c := range preload {
			parts = append(parts, ports.ToolCallPart(c))
		}
		conversation.Append(conv, ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginUser, Parts: parts}, a.now())
		if err := a.runTools(ctx, conv, preload, ports.Caller{Kind: ports.CallerUser, ID: "user"}); err != nil {
			return err
		}
	}
	return nil
}

// turns calls the model, then runs the tools it asks for, until its final
// answer or the turn limit.
func (a *Agent) turns(ctx context.Context, conv *ports.Conversation, res *resolver, usage *ports.Usage) error {
	if a.tools != nil && !a.llm.Capabilities().Tools {
		// The request goes out without tools; the thread says so (F1-8).
		a.hub.emit(conv.ID, Notice{Code: errcode.AgentToolsUnavailable, Params: map[string]string{"model": a.cfg.Model}})
	}
	for turn := 0; ; turn++ {
		if turn == a.cfg.MaxTurns {
			return &TurnLimitError{Max: a.cfg.MaxTurns}
		}
		if err := a.summarize(ctx, conv); err != nil {
			return err
		}
		req, err := a.request(ctx, conv, res)
		if err != nil {
			return err
		}
		reply, err := a.complete(ctx, conv.ID, req)
		if err != nil {
			return err
		}
		usage.InputTokens += reply.done.Usage.InputTokens
		usage.OutputTokens += reply.done.Usage.OutputTokens
		msg := reply.message()
		if msg.Usage != nil {
			msg.Usage.SkillTokens = a.cfg.SkillTokens + loadedSkills(conv)
		}
		conversation.Append(conv, msg, a.now())
		if len(reply.calls) == 0 {
			return nil
		}
		if err := a.runTools(ctx, conv, reply.calls, ports.Caller{Kind: ports.CallerAgent, ID: "agent"}); err != nil {
			return err
		}
	}
}

// runTools runs the tool calls of a turn, in order, and adds their results
// to the history in a single message. A refusal or a failure is a result
// like any other, returned to the model. On error (cancellation, journal
// unavailable), the remaining calls are marked not executed so that the
// history stays valid, then the loop stops.
func (a *Agent) runTools(ctx context.Context, conv *ports.Conversation, calls []ports.ToolCall, caller ports.Caller) error {
	results := make([]ports.ToolResultPart, 0, len(calls))
	var stop error
	for _, call := range calls {
		if stop != nil {
			results = append(results, ports.ToolResultPart{CallID: call.ID, Content: "not executed: turn interrupted", IsError: true})
			continue
		}
		a.hub.emit(conv.ID, a.started(call))
		start := time.Now()
		res, err := a.execute(ctx, conv, call, caller)
		data := viewData(res)
		a.hub.emit(conv.ID, ToolCallFinished{
			CallID: call.ID, Name: call.Name, Status: res.Status, Decision: res.Decision,
			Untrusted: res.Untrusted, Duration: time.Since(start), Result: res.Text(), Data: data, Error: res.Error,
		})
		results = append(results, ports.ToolResultPart{
			CallID:    call.ID,
			Content:   res.Text(),
			IsError:   res.Status != command.StatusSuccess,
			Untrusted: res.Untrusted,
			Data:      data,
			Usage:     res.Output.Usage,
		})
		// Immediate contamination: the next call of the same turn already sees
		// it. An untrusted result the user's settings spare still goes to the
		// model as external content, without marking the conversation
		// (ADR 0048).
		if res.Contaminates && !conv.Contaminated {
			conversation.MarkContaminated(conv)
			a.hub.emit(conv.ID, Contaminated{})
		}
		if err != nil {
			stop = fmt.Errorf("agent: tool %s: %w", call.Name, err)
		}
	}
	conversation.Append(conv, conversation.ToolMessage(results), a.now())
	return stop
}

// viewData is the structured data of a result for its view (ADR 0011): only
// a successful call carries it.
func viewData(res command.Result) json.RawMessage {
	if res.Status != command.StatusSuccess || len(res.Output.Data) == 0 {
		return nil
	}
	return res.Output.Data
}

// started is the start of a call, as it reads in the thread: a call to a
// tool Kleia does not know reads by its name, with no object (F1-8).
func (a *Agent) started(call ports.ToolCall) ToolCallStarted {
	if a.tools == nil {
		return ToolCallStarted{Call: call}
	}
	object, known := a.tools.Describe(call.Name, call.Args)
	return ToolCallStarted{Call: call, Known: known, Object: object}
}

func (a *Agent) execute(ctx context.Context, conv *ports.Conversation, call ports.ToolCall, caller ports.Caller) (command.Result, error) {
	if a.tools == nil {
		return command.Result{Status: command.StatusUnknownTool, Note: "no tool available"}, nil
	}
	inv := command.Invocation{
		Conversation: conv.ID,
		Chain:        []ports.Caller{caller},
		Contaminated: conv.Contaminated,
		CallID:       call.ID,
	}
	// A tool learns what remains of the context window (a skill too large
	// for it is refused, E18-9). Attachments count as the estimator of the
	// model counts them (E17-15).
	if caps := a.llm.Capabilities(); caps.ContextWindow > 0 {
		est := attachment.Estimator{Caps: caps, Limits: a.limits}
		used := summary.Estimate(summary.Context(conv), est) + skill.Tokens(a.cfg.System)
		ctx = skill.WithBudget(ctx, max(caps.ContextWindow-used, 0))
	}
	res, err := a.tools.Execute(ctx, inv, call)
	if err != nil {
		return res, fmt.Errorf("execution: %w", err)
	}
	return res, nil
}

// loadedSkills estimates the tokens of the skills loaded in the context sent
// to the model: the successful results of skills.load.
func loadedSkills(conv *ports.Conversation) int {
	loads := map[string]bool{}
	n := 0
	for _, m := range summary.Context(conv) {
		for _, p := range m.Parts {
			switch p := p.(type) {
			case ports.ToolCallPart:
				if p.Name == skill.LoadTool {
					loads[p.ID] = true
				}
			case ports.ToolResultPart:
				if loads[p.CallID] && !p.IsError {
					n += skill.Tokens(p.Content)
				}
			}
		}
	}
	return n
}

// request builds the model request: the history, earlier images the model
// cannot read as their placeholder, then every attachment resolved, in
// order. A provider adapter never receives an AttachmentPart.
func (a *Agent) request(ctx context.Context, conv *ports.Conversation, res *resolver) (ports.Request, error) {
	var tools []ports.ToolSpec
	if a.tools != nil && a.llm.Capabilities().Tools {
		tools = a.tools.Tools(ctx, conv.ID)
	}
	msgs, err := res.messages(ctx, omitUnreadable(summary.Context(conv), a.llm.Capabilities()))
	if err != nil {
		return ports.Request{}, err
	}
	for _, n := range res.notices() {
		a.hub.emit(conv.ID, n)
	}
	return ports.Request{
		Tools:       tools,
		Model:       a.cfg.Model,
		System:      a.cfg.System,
		Messages:    msgs,
		MaxTokens:   a.cfg.MaxTokens,
		Temperature: a.cfg.Temperature,
	}, nil
}

// summarize summarises the conversation if needed. A summary failure does
// not stop the loop (the full context is sent), except on cancellation.
func (a *Agent) summarize(ctx context.Context, conv *ports.Conversation) error {
	if a.sum == nil {
		return nil
	}
	var tools []ports.ToolSpec
	if a.tools != nil && a.llm.Capabilities().Tools {
		tools = a.tools.Tools(ctx, conv.ID)
	}
	if _, err := a.sum.Maybe(ctx, conv, a.cfg.System, tools...); err != nil && ctx.Err() != nil {
		return fmt.Errorf("agent: %w", ctx.Err())
	}
	return nil
}

// reply is the model's complete answer to a request.
type reply struct {
	text     strings.Builder
	calls    []ports.ToolCall
	provider []ports.ProviderPart
	done     ports.Done
}

func (r *reply) message() ports.Message {
	var parts []ports.Part
	if r.text.Len() > 0 {
		parts = append(parts, ports.TextPart{Text: r.text.String()})
	}
	for _, c := range r.calls {
		parts = append(parts, ports.ToolCallPart(c))
	}
	for _, p := range r.provider {
		parts = append(parts, p)
	}
	m := ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: parts}
	if r.done.Usage.InputTokens > 0 || r.done.Usage.OutputTokens > 0 {
		u := r.done.Usage
		m.Usage = &ports.MessageUsage{
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			Cost: u.Cost, Reported: u.Reported,
		}
	}
	return m
}

// complete calls the model and reads the stream to its end.
func (a *Agent) complete(ctx context.Context, conv ports.ConversationID, req ports.Request) (*reply, error) {
	events, err := a.llm.Complete(ctx, req)
	if err != nil {
		return nil, &modelError{op: "model call", err: err}
	}
	r := &reply{}
	for e := range events {
		switch e := e.(type) {
		case ports.TextDelta:
			r.text.WriteString(e.Text)
			a.hub.emit(conv, TextDelta(e))
		case ports.ToolCall:
			r.calls = append(r.calls, e)
		case ports.ProviderData:
			r.provider = append(r.provider, ports.ProviderPart(e))
		case ports.Done:
			r.done = e
		case ports.Failure:
			return nil, &modelError{op: "model response", err: e.Err}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	return r, nil
}
