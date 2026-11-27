package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func waitPending(t *testing.T, s *wails.ApprovalService, n int) []wails.PendingApproval {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if p := s.Pending(); len(p) == n {
			return p
		}
	}
	t.Fatalf("%d pending validations expected", n)
	return nil
}

func TestApprovalAnswered(t *testing.T) {
	s := wails.NewApprovalService(nil)
	type result struct {
		d   ports.Decision
		err error
	}
	got := make(chan result, 1)
	go func() {
		d, err := s.Approve(context.Background(), ports.ApprovalRequest{
			ID: "a1", Tool: "email.send", Conversation: "c", Reason: ports.ReasonPolicy,
			Scopes: []ports.Scope{ports.ScopeOnce, ports.ScopeSession},
		})
		got <- result{d, err}
	}()
	p := waitPending(t, s, 1)
	if p[0].ID != "a1" || p[0].Conversation != "c" || p[0].Tool != "email.send" {
		t.Fatalf("pending %+v", p)
	}
	edited := json.RawMessage(`{"to":"a"}`)
	if err := s.Respond("a1", wails.ApprovalResponse{Verdict: "approved", Scope: "session", EditedArgs: edited}); err != nil {
		t.Fatal(err)
	}
	r := <-got
	if r.err != nil || r.d.Verdict != ports.VerdictApproved || r.d.Scope != ports.ScopeSession || string(r.d.EditedArgs) != `{"to":"a"}` {
		t.Errorf("%+v", r)
	}
	if err := s.Respond("a1", wails.ApprovalResponse{Verdict: "approved"}); err == nil {
		t.Error("answered twice")
	} else if c, _ := errcode.As(err); c.Code != errcode.ApprovalNotFound {
		t.Errorf("%v", err)
	}
}

func TestSessionScopeOnlyWhenOffered(t *testing.T) {
	s := wails.NewApprovalService(nil)
	got := make(chan ports.Decision, 1)
	go func() {
		d, _ := s.Approve(context.Background(), ports.ApprovalRequest{ID: "a", Scopes: []ports.Scope{ports.ScopeOnce}, Reason: ports.ReasonContaminated})
		got <- d
	}()
	waitPending(t, s, 1)
	_ = s.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "session"})
	if d := <-got; d.Scope != ports.ScopeOnce {
		t.Errorf("scope %s on a tainted conversation", d.Scope)
	}
}

func TestRefusalCarriesTheNote(t *testing.T) {
	s := wails.NewApprovalService(nil)
	got := make(chan ports.Decision, 1)
	go func() {
		d, _ := s.Approve(context.Background(), ports.ApprovalRequest{ID: "a"})
		got <- d
	}()
	waitPending(t, s, 1)
	_ = s.Respond("a", wails.ApprovalResponse{Verdict: "rejected", Note: "not to Julien"})
	if d := <-got; d.Verdict != ports.VerdictRejected || d.Note != "not to Julien" {
		t.Errorf("%+v", d)
	}
}

func TestNoAnswerNoExecution(t *testing.T) {
	s := wails.NewApprovalService(nil)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() {
		d, err := s.Approve(ctx, ports.ApprovalRequest{ID: "a"})
		if d.Verdict == ports.VerdictApproved {
			err = errors.New("approved without answer")
		}
		got <- err
	}()
	waitPending(t, s, 1)
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if len(s.Pending()) != 0 {
		t.Error("still pending")
	}
}

// A permission request (ADR 0079): "this conversation" only when offered,
// and the asked permission reaches the dialog.
func TestConversationScopeOnlyWhenOffered(t *testing.T) {
	s := wails.NewApprovalService(nil)
	ask := func(id string, scopes ...ports.Scope) <-chan ports.Decision {
		got := make(chan ports.Decision, 1)
		go func() {
			d, _ := s.Approve(context.Background(), ports.ApprovalRequest{ID: ports.ApprovalID(id), Scopes: scopes, View: ports.ViewPermission,
				Permission: &ports.PermissionAsk{Tool: "files.write", Level: ports.LevelAuto, Reason: "to save the report",
					Constraints: &ports.Constraints{Folders: []string{"/home/me/Projects"}}, AboveCeiling: len(scopes) == 1}})
			got <- d
		}()
		return got
	}
	offered := ask("a", ports.ScopeOnce, ports.ScopeConversation)
	p := waitPending(t, s, 1)
	if perm := p[0].Permission; perm == nil || perm.Tool != "files.write" || perm.Level != "auto" || perm.Reason != "to save the report" ||
		perm.Constraints == nil || perm.Constraints.Folders[0] != "/home/me/Projects" || perm.AboveCeiling {
		t.Fatalf("permission %+v", p[0].Permission)
	}
	_ = s.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation"})
	if d := <-offered; d.Scope != ports.ScopeConversation {
		t.Errorf("scope %s, expected conversation", d.Scope)
	}
	withheld := ask("b", ports.ScopeOnce)
	if p := waitPending(t, s, 1); p[0].Permission == nil || !p[0].Permission.AboveCeiling {
		t.Fatalf("permission %+v", p[0].Permission)
	}
	_ = s.Respond("b", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation"})
	if d := <-withheld; d.Scope != ports.ScopeOnce {
		t.Errorf("scope %s when only once is offered", d.Scope)
	}
}

// In a contaminated conversation, "yes, always, even in contaminated
// conversations" reaches the core with where to save it (ADR 0079); a
// clean conversation never sends it.
func TestEvenContaminatedOnlyInAContaminatedConversation(t *testing.T) {
	s := wails.NewApprovalService(nil)
	ask := func(id string, contaminated bool) <-chan ports.Decision {
		got := make(chan ports.Decision, 1)
		go func() {
			d, _ := s.Approve(context.Background(), ports.ApprovalRequest{ID: ports.ApprovalID(id), Contaminated: contaminated,
				Scopes: []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}})
			got <- d
		}()
		return got
	}
	tainted := ask("a", true)
	waitPending(t, s, 1)
	_ = s.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "defaults", EvenContaminated: true})
	if d := <-tainted; d.Scope != ports.ScopeDefaults || !d.EvenContaminated {
		t.Errorf("%+v", d)
	}
	clean := ask("b", false)
	waitPending(t, s, 1)
	_ = s.Respond("b", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation", EvenContaminated: true})
	if d := <-clean; d.EvenContaminated {
		t.Errorf("%+v in a clean conversation", d)
	}
}
