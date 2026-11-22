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

// Event est un événement de la boucle, émis vers l'interface dans l'ordre où
// il se produit. L'interface est fermée.
type Event interface{ isAgentEvent() }

// TextDelta est un morceau de la réponse du modèle, au fil de l'eau.
type TextDelta struct {
	Text string
}

// ToolCallStarted signale le début d'un appel d'outil.
type ToolCallStarted struct {
	Call ports.ToolCall
}

// ApprovalRequested signale qu'une validation de l'utilisateur est attendue.
type ApprovalRequested struct {
	Request ports.ApprovalRequest
}

// ApprovalResolved signale la réponse de l'utilisateur (ou son absence).
type ApprovalResolved struct {
	ID      ports.ApprovalID
	Verdict ports.Verdict
}

// ToolCallFinished signale la fin d'un appel d'outil.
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
}

// ToolsUnavailable signale que le modèle ne gère pas les appels d'outils :
// la requête part sans outils.
type ToolsUnavailable struct{}

// Contaminated signale que la conversation vient d'être contaminée.
type Contaminated struct{}

// Notice tells the user something about the conversation that is not an
// error, as a code and its parameters (e.g. errcode.AttachmentImagesOmitted
// when the conversation switches to a model without image support).
type Notice struct {
	Code   errcode.Code
	Params map[string]string
}

// Finished termine le traitement d'un message. Err est nul en cas de succès.
type Finished struct {
	Usage ports.Usage
	Err   error
}

func (TextDelta) isAgentEvent()         {}
func (ToolCallStarted) isAgentEvent()   {}
func (ApprovalRequested) isAgentEvent() {}
func (ApprovalResolved) isAgentEvent()  {}
func (ToolCallFinished) isAgentEvent()  {}
func (Contaminated) isAgentEvent()      {}
func (Notice) isAgentEvent()            {}
func (ToolsUnavailable) isAgentEvent()  {}
func (Finished) isAgentEvent()          {}

// Sink reçoit les événements d'une conversation. Il est appelé depuis la
// goroutine de Send, dans l'ordre : il doit rendre la main rapidement.
type Sink func(conv ports.ConversationID, e Event)

// Hub diffuse les événements de la boucle et des validations vers un Sink
// (l'interface). Un Hub nil n'émet rien.
type Hub struct {
	sink Sink
}

// NewHub crée un Hub.
func NewHub(sink Sink) *Hub {
	return &Hub{sink: sink}
}

func (h *Hub) emit(conv ports.ConversationID, e Event) {
	if h == nil || h.sink == nil {
		return
	}
	h.sink(conv, e)
}

// Approver enveloppe l'Approver de l'interface pour émettre les événements de
// validation à leur place dans le flux.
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
		return d, fmt.Errorf("validation : %w", err)
	}
	return d, nil
}
