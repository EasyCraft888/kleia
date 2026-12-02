package wails

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ApprovalResponse is the user's answer to a validation.
type ApprovalResponse struct {
	// Verdict: approved or rejected.
	Verdict string `json:"verdict"`
	// Scope: once, session, conversation or defaults (only when offered).
	Scope string `json:"scope,omitempty"`
	// EvenContaminated: "yes, always, even in contaminated conversations"
	// (ADR 0079), saved where Scope says: conversation or defaults.
	EvenContaminated bool `json:"evenContaminated,omitempty"`
	// Note is sent to the model when the action is refused.
	Note string `json:"note,omitempty"`
	// EditedArgs replaces the arguments (dedicated view, generated form);
	// they are validated again against the tool's schema.
	EditedArgs json.RawMessage `json:"editedArgs,omitempty"`
}

// PendingApproval is a validation waiting for the user.
type PendingApproval struct {
	Conversation string `json:"conversation"`
	ApprovalEvent
	// RequestedAt is an RFC 3339 date.
	RequestedAt string `json:"requestedAt"`
}

type pending struct {
	request ports.ApprovalRequest
	at      time.Time
	answer  chan ports.Decision
}

// ApprovalService implements ports.Approver for the interface: a request
// waits until the user answers. No answer, no execution: a cancelled
// request (Stop, Esc) is a refusal, never an automatic approval.
type ApprovalService struct {
	mu       sync.Mutex
	pending  map[ports.ApprovalID]*pending
	now      func() time.Time
	observer ApprovalObserver
}

// ApprovalObserver follows the pending validations (notification centre).
type ApprovalObserver interface {
	ValidationRequested(PendingApproval)
	ValidationResolved(id string)
}

var _ ports.Approver = (*ApprovalService)(nil)

// NewApprovalService creates the service. observer follows the pending
// validations (notification centre); it may be nil.
func NewApprovalService(observer ApprovalObserver) *ApprovalService {
	return &ApprovalService{pending: map[ports.ApprovalID]*pending{}, now: time.Now, observer: observer}
}

// Approve implements ports.Approver: it blocks until Respond or ctx ends.
func (service *ApprovalService) Approve(ctx context.Context, request ports.ApprovalRequest) (ports.Decision, error) {
	waiting := &pending{request: request, at: service.now(), answer: make(chan ports.Decision, 1)}
	service.mu.Lock()
	service.pending[request.ID] = waiting
	observer := service.observer
	service.mu.Unlock()
	if observer != nil {
		observer.ValidationRequested(pendingOf(waiting))
	}
	defer func() {
		service.mu.Lock()
		delete(service.pending, request.ID)
		service.mu.Unlock()
		if observer != nil {
			observer.ValidationResolved(string(request.ID))
		}
	}()
	select {
	case decision := <-waiting.answer:
		return decision, nil
	case <-ctx.Done():
		return ports.Decision{Verdict: ports.VerdictRejected}, fmt.Errorf("approval: %w", context.Cause(ctx))
	}
}

// Respond answers a pending validation.
func (service *ApprovalService) Respond(id string, response ApprovalResponse) error {
	service.mu.Lock()
	waiting, ok := service.pending[ports.ApprovalID(id)]
	if ok {
		delete(service.pending, ports.ApprovalID(id))
	}
	service.mu.Unlock()
	if !ok {
		return fail(errcode.New(errcode.ApprovalNotFound, "id", id))
	}
	decision := ports.Decision{Verdict: ports.VerdictRejected, Note: response.Note}
	if response.Verdict == string(ports.VerdictApproved) {
		decision = ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: response.EditedArgs, Scope: ports.ScopeOnce}
		if scope := ports.Scope(response.Scope); scope != "" && offers(waiting.request.Scopes, scope) {
			decision.Scope = scope
			decision.EvenContaminated = response.EvenContaminated && waiting.request.Contaminated && scope != ports.ScopeOnce
		}
	}
	waiting.answer <- decision
	return nil
}

func offers(scopes []ports.Scope, scope ports.Scope) bool {
	for _, offered := range scopes {
		if offered == scope {
			return true
		}
	}
	return false
}

// Pending lists the validations waiting for the user, oldest first (the
// dialog's queue, a conversation reopened while one is pending).
func (service *ApprovalService) Pending() []PendingApproval {
	service.mu.Lock()
	list := make([]*pending, 0, len(service.pending))
	for _, waiting := range service.pending {
		list = append(list, waiting)
	}
	service.mu.Unlock()
	sort.Slice(list, func(first, second int) bool { return list[first].at.Before(list[second].at) })
	out := make([]PendingApproval, 0, len(list))
	for _, waiting := range list {
		out = append(out, pendingOf(waiting))
	}
	return out
}

func pendingOf(waiting *pending) PendingApproval {
	return PendingApproval{
		Conversation:  string(waiting.request.Conversation),
		ApprovalEvent: approvalEvent(waiting.request),
		RequestedAt:   waiting.at.Format(time.RFC3339),
	}
}
