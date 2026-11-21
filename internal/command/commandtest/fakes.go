package commandtest

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// Log enregistre l'ordre des étapes observées par les doublures.
type Log struct {
	mu    sync.Mutex
	steps []string
}

// Add ajoute une étape.
func (l *Log) Add(step string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.steps = append(l.steps, step)
}

// Steps renvoie les étapes dans l'ordre.
func (l *Log) Steps() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.steps...)
}

// Approver est un Approver scénarisé. Decide, si renseignée, fixe la décision ;
// sinon tout est approuvé une fois.
type Approver struct {
	Decide func(ctx context.Context, req ports.ApprovalRequest) (ports.Decision, error)
	Log    *Log
	mu     sync.Mutex
	reqs   []ports.ApprovalRequest
}

// Approve implémente ports.Approver.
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

// Requests renvoie les demandes reçues.
func (a *Approver) Requests() []ports.ApprovalRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]ports.ApprovalRequest(nil), a.reqs...)
}

// Journal est un journal en mémoire. Err, si renseignée, est renvoyée par
// chaque Record.
type Journal struct {
	Err     error
	Log     *Log
	mu      sync.Mutex
	entries []ports.JournalEntry
}

// Record implémente ports.Journal.
func (j *Journal) Record(_ context.Context, e ports.JournalEntry) error {
	j.mu.Lock()
	j.entries = append(j.entries, e)
	j.mu.Unlock()
	j.Log.Add("journal")
	return j.Err
}

// Entries renvoie les entrées enregistrées.
func (j *Journal) Entries() []ports.JournalEntry {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]ports.JournalEntry(nil), j.entries...)
}
