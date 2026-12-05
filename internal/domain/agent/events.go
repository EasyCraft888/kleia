package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Event is an event of the loop, emitted to the interface in the order it
// occurs. The interface is closed.
type Event interface{ isAgentEvent() }

// TextDelta is a chunk of the model's answer, as it streams.
type TextDelta struct {
	Text string
}

// ToolCallStarted signals the start of a tool call.
type ToolCallStarted struct {
	Call ports.ToolCall
	// Known tells whether Kleia knows the tool (a built-in one): its call
	// reads as an action, on Object (Tools.Describe, F1-8).
	Known  bool
	Object string
}

// ApprovalRequested signals that a validation by the user is awaited.
type ApprovalRequested struct {
	Request ports.ApprovalRequest
	// Explaining: a summary of its command is being written, and an
	// ApprovalExplained follows (ADR 0070).
	Explaining bool
}

// ApprovalExplained carries the summary of the command an awaited
// validation shows (ADR 0070), after an ApprovalRequested that was
// Explaining and before ApprovalResolved, unless the user answered first.
// An empty Summary: none could be written.
type ApprovalExplained struct {
	ID      ports.ApprovalID
	Summary string
}

// ApprovalResolved signals the user's answer (or the lack of one).
type ApprovalResolved struct {
	ID      ports.ApprovalID
	Verdict ports.Verdict
}

// ToolCallFinished signals the end of a tool call.
type ToolCallFinished struct {
	CallID    string
	Name      string
	Status    command.Status
	Decision  ports.DecisionKind
	Untrusted bool
	Duration  time.Duration
	// Result is the text returned to the model (output, or the reason of a
	// refusal or failure), shown in the expanded tool block.
	Result string
	// Data is the structured data of a successful result for its view
	// (ADR 0011); never sent to the model.
	Data json.RawMessage
	// Error is the coded error of a failed call, when its tool gave one
	// (command.Result.Error): the interface shows it instead of the
	// generic failure.
	Error *errcode.Error
}

// Contaminated signals that the conversation has just been contaminated.
type Contaminated struct{}

// Notice tells the user something about the conversation that is not an
// error, as a code and its parameters (e.g. errcode.AttachmentImagesOmitted
// when the conversation switches to a model without image support).
type Notice struct {
	Code   errcode.Code
	Params map[string]string
}

// SubAgentEnded signals the end of a sub-agent working in the background
// (E37-3, ADR 0061), on the delegate call that started it: it may come
// after the call finished, and after the message's Finished when the end
// of the message stopped it.
type SubAgentEnded struct {
	// CallID is the delegate call that started the sub-agent.
	CallID string
	Name   string
	// Status is success, or failed, timeout or cancelled (stopped).
	Status command.Status
	// Code says why it did not succeed (subagent.stopped,
	// subagent.stopped_answer_ended, agent.turn_limit, model.failed...).
	Code errcode.Code
	// Result is the sub-agent's answer, on success.
	Result string
	// Untrusted: the answer may carry external content.
	Untrusted bool
	// Usage are the sub-agent's model calls, priced.
	Usage []ports.MessageUsage
}

// SubAgentStep tells what a sub-agent working in the background does
// (E37-4): the tool it runs, then Tool "" once that call returned. It never
// carries the call's arguments nor its result.
type SubAgentStep struct {
	// CallID is the delegate call that started the sub-agent.
	CallID string
	Name   string
	Tool   string
}

// Finished ends the processing of a message. Err is nil on success.
type Finished struct {
	Usage ports.Usage
	Err   error
}

// Suggested carries the next message the light model suggests once a turn
// ended properly (F15-4, ADR 0098): untrusted text the user may take with
// Tab, never sent on its own, never journaled nor stored. It comes after
// the turn's Finished, or never.
type Suggested struct {
	Text string
}

func (TextDelta) isAgentEvent()         {}
func (ToolCallStarted) isAgentEvent()   {}
func (ApprovalRequested) isAgentEvent() {}
func (ApprovalResolved) isAgentEvent()  {}
func (ApprovalExplained) isAgentEvent() {}
func (ToolCallFinished) isAgentEvent()  {}
func (Contaminated) isAgentEvent()      {}
func (Notice) isAgentEvent()            {}
func (SubAgentEnded) isAgentEvent()     {}
func (SubAgentStep) isAgentEvent()      {}
func (Finished) isAgentEvent()          {}
func (Suggested) isAgentEvent()         {}

// Sink receives the events of a conversation. It may be called from several
// goroutines at once (the loop, the sub-agents working in the background,
// E37-3); the events of one goroutine keep their order. It must return
// quickly.
type Sink func(conv ports.ConversationID, e Event)

// Hub broadcasts the events of the loop and of the validations to a Sink
// (the interface). A nil Hub emits nothing.
type Hub struct {
	sink      Sink
	explainer Explainer
}

// Explainer summarizes the command an approval request shows.
type Explainer interface {
	// Explains tells, at once, whether the request gets a summary.
	Explains(req ports.ApprovalRequest) bool
	// Explain writes it; false when it could not. It must return once ctx
	// is cancelled.
	Explain(ctx context.Context, req ports.ApprovalRequest) (string, bool)
}

// Explaining makes the validations of the Hub's Approvers carry a summary
// of their command, written while the user reads the dialog (ADR 0070).
func (h *Hub) Explaining(e Explainer) *Hub {
	h.explainer = e
	return h
}

// NewHub creates a Hub.
func NewHub(sink Sink) *Hub {
	return &Hub{sink: sink}
}

func (h *Hub) emit(conv ports.ConversationID, e Event) {
	if h == nil || h.sink == nil {
		return
	}
	h.sink(conv, e)
}

// Approver wraps the interface's Approver to emit the validation events at
// their place in the stream.
func (h *Hub) Approver(inner ports.Approver) ports.Approver {
	return &relayApprover{hub: h, inner: inner}
}

type relayApprover struct {
	hub   *Hub
	inner ports.Approver
}

func (r *relayApprover) Approve(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error) {
	explaining := r.hub != nil && r.hub.explainer != nil && r.hub.explainer.Explains(req)
	r.hub.emit(req.Conversation, ApprovalRequested{Request: req, Explaining: explaining})
	done := func() {}
	if explaining {
		done = r.explain(ctx, req)
	}
	d, err := r.inner.Approve(ctx, req)
	done()
	verdict := d.Verdict
	if err != nil || verdict != ports.VerdictApproved {
		verdict = ports.VerdictRejected
	}
	r.hub.emit(req.Conversation, ApprovalResolved{ID: req.ID, Verdict: verdict})
	if err != nil {
		return d, fmt.Errorf("validation: %w", err)
	}
	return d, nil
}

// explain writes the summary of the request while the user decides, and
// emits it (empty when none could be written) unless the user answered
// first. The returned func cancels the
// summary and waits for it, so ApprovalExplained never follows
// ApprovalResolved.
func (r *relayApprover) explain(ctx context.Context, req ports.ApprovalRequest) func() {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		summary, ok := r.hub.explainer.Explain(ctx, req)
		if !ok {
			summary = ""
		}
		if ctx.Err() == nil {
			r.hub.emit(req.Conversation, ApprovalExplained{ID: req.ID, Summary: summary})
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}
