package agent

import (
	"context"
	"encoding/json"
	"fmt"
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
}

// ApprovalRequested signals that a validation by the user is awaited.
type ApprovalRequested struct {
	Request ports.ApprovalRequest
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

// ToolCallProgress tells how far a running call is, from 0 to 100, when
// its tool reports it (command.ReportProgress): a transcription.
type ToolCallProgress struct {
	CallID  string
	Percent int
}

// ToolsUnavailable signals that the model does not handle tool calls:
// the request goes out without tools.
type ToolsUnavailable struct{}

// Contaminated signals that the conversation has just been contaminated.
type Contaminated struct{}

// Notice tells the user something about the conversation that is not an
// error, as a code and its parameters (e.g. errcode.AttachmentImagesOmitted
// when the conversation switches to a model without image support).
type Notice struct {
	Code   errcode.Code
	Params map[string]string
}

// Finished ends the processing of a message. Err is nil on success.
type Finished struct {
	Usage ports.Usage
	Err   error
}

func (TextDelta) isAgentEvent()         {}
func (ToolCallStarted) isAgentEvent()   {}
func (ApprovalRequested) isAgentEvent() {}
func (ApprovalResolved) isAgentEvent()  {}
func (ToolCallFinished) isAgentEvent()  {}
func (ToolCallProgress) isAgentEvent()  {}
func (Contaminated) isAgentEvent()      {}
func (Notice) isAgentEvent()            {}
func (ToolsUnavailable) isAgentEvent()  {}
func (Finished) isAgentEvent()          {}

// Sink receives the events of a conversation. It is called from the
// goroutine of Send, in order: it must return quickly.
type Sink func(conv ports.ConversationID, e Event)

// Hub broadcasts the events of the loop and of the validations to a Sink
// (the interface). A nil Hub emits nothing.
type Hub struct {
	sink Sink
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
	r.hub.emit(req.Conversation, ApprovalRequested{Request: req})
	d, err := r.inner.Approve(ctx, req)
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
