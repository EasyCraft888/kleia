package commandtest

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// Log records the order of the steps observed by the doubles.
type Log struct {
	mu    sync.Mutex
	steps []string
}

// Add appends a step.
func (l *Log) Add(step string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.steps = append(l.steps, step)
}

// Steps returns the steps in order.
func (l *Log) Steps() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.steps...)
}

// Approver is a scripted Approver. Decide, if set, fixes the decision;
// otherwise everything is approved once.
type Approver struct {
	Decide func(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error)
	Log    *Log
	mu     sync.Mutex
	reqs   []ports.ApprovalRequest
}

// Approve implements ports.Approver.
func (a *Approver) Approve(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error) {
	a.mu.Lock()
	a.reqs = append(a.reqs, req)
	a.mu.Unlock()
	a.Log.Add("approve")
	if a.Decide != nil {
		return a.Decide(ctx, req)
	}
	return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
}

// Requests returns the requests received.
func (a *Approver) Requests() []ports.ApprovalRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]ports.ApprovalRequest(nil), a.reqs...)
}

// Journal is an in-memory journal. Err, if set, is returned by
// each Record.
type Journal struct {
	Err     error
	Log     *Log
	mu      sync.Mutex
	entries []ports.JournalEntry
}

// Record implements ports.Journal.
func (j *Journal) Record(_ context.Context, e ports.JournalEntry) error {
	j.mu.Lock()
	j.entries = append(j.entries, e)
	j.mu.Unlock()
	j.Log.Add("journal")
	return j.Err
}

// Entries returns the entries recorded.
func (j *Journal) Entries() []ports.JournalEntry {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]ports.JournalEntry(nil), j.entries...)
}
