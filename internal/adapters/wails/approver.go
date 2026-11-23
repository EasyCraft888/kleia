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
	// Scope: once or session (only when offered).
	Scope string `json:"scope,omitempty"`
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
	req    ports.ApprovalRequest
	at     time.Time
	answer chan ports.Decision
}

// ApprovalService implements ports.Approver for the interface: a request
// waits until the user answers. No answer, no execution: a cancelled
// request (Stop, Esc) is a refusal, never an automatic approval.
type ApprovalService struct {
	gated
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

var _ ports.Approver = ApprovalPort(nil)

// ApprovalPort is the ports.Approver side of the service, for the security
// core. It is not a method: every exported method of a bound service is
// callable from the window, and gated while locked, but a validation raised
// by background work waits on its context instead (ADR 0042).
func ApprovalPort(s *ApprovalService) ports.Approver { return approvalPort{s} }

type approvalPort struct{ s *ApprovalService }

func (p approvalPort) Approve(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error) {
	return p.s.approve(ctx, req)
}

// NewApprovalService creates the service. observer follows the pending
// validations (notification centre); it may be nil.
func NewApprovalService(observer ApprovalObserver) *ApprovalService {
	return &ApprovalService{pending: map[ports.ApprovalID]*pending{}, now: time.Now, observer: observer}
}

// approve implements ports.Approver: it blocks until Respond or ctx ends.
func (s *ApprovalService) approve(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error) {
	p := &pending{req: req, at: s.now(), answer: make(chan ports.Decision, 1)}
	s.mu.Lock()
	s.pending[req.ID] = p
	observer := s.observer
	s.mu.Unlock()
	if observer != nil {
		observer.ValidationRequested(pendingOf(p))
	}
	defer func() {
		s.mu.Lock()
		delete(s.pending, req.ID)
		s.mu.Unlock()
		if observer != nil {
			observer.ValidationResolved(string(req.ID))
		}
	}()
	select {
	case d := <-p.answer:
		return d, nil
	case <-ctx.Done():
		return ports.Decision{Verdict: ports.VerdictRejected}, fmt.Errorf("approval: %w", context.Cause(ctx))
	}
}

// Respond answers a pending validation.
func (s *ApprovalService) Respond(id string, r ApprovalResponse) error {
	if err := s.closed(); err != nil {
		return err
	}
	s.mu.Lock()
	p, ok := s.pending[ports.ApprovalID(id)]
	if ok {
		delete(s.pending, ports.ApprovalID(id))
	}
	s.mu.Unlock()
	if !ok {
		return fail(errcode.New(errcode.ApprovalNotFound, "id", id))
	}
	d := ports.Decision{Verdict: ports.VerdictRejected, Note: r.Note}
	if r.Verdict == string(ports.VerdictApproved) {
		d = ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: r.EditedArgs, Scope: ports.ScopeOnce}
		if r.Scope == string(ports.ScopeSession) && offers(p.req.Scopes, ports.ScopeSession) {
			d.Scope = ports.ScopeSession
		}
	}
	p.answer <- d
	return nil
}

func offers(scopes []ports.Scope, s ports.Scope) bool {
	for _, x := range scopes {
		if x == s {
			return true
		}
	}
	return false
}

// Pending lists the validations waiting for the user, oldest first (the
// dialog's queue, a conversation reopened while one is pending).
func (s *ApprovalService) Pending() ([]PendingApproval, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	list := make([]*pending, 0, len(s.pending))
	for _, p := range s.pending {
		list = append(list, p)
	}
	s.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].at.Before(list[j].at) })
	out := make([]PendingApproval, 0, len(list))
	for _, p := range list {
		out = append(out, pendingOf(p))
	}
	return out, nil
}

func pendingOf(p *pending) PendingApproval {
	return PendingApproval{
		Conversation:  string(p.req.Conversation),
		ApprovalEvent: approvalEvent(p.req),
		RequestedAt:   p.at.Format(time.RFC3339),
	}
}
