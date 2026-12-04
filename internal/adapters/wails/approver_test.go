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

func waitPending(t *testing.T, service *wails.ApprovalService, count int) []wails.PendingApproval {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if pending := service.Pending(); len(pending) == count {
			return pending
		}
	}
	t.Fatalf("%d pending validations expected", count)
	return nil
}

func TestApprovalAnswered(t *testing.T) {
	service := wails.NewApprovalService(nil)
	type result struct {
		decision ports.Decision
		err      error
	}
	got := make(chan result, 1)
	go func() {
		decision, err := service.Approve(context.Background(), ports.ApprovalRequest{
			ID: "a1", Tool: "email.send", Conversation: "c", Reason: ports.ReasonPolicy,
			Scopes: []ports.Scope{ports.ScopeOnce, ports.ScopeSession},
		})
		got <- result{decision, err}
	}()
	pending := waitPending(t, service, 1)
	if pending[0].ID != "a1" || pending[0].Conversation != "c" || pending[0].Tool != "email.send" {
		t.Fatalf("pending %+v", pending)
	}
	edited := json.RawMessage(`{"to":"a"}`)
	if err := service.Respond("a1", wails.ApprovalResponse{Verdict: "approved", Scope: "session", EditedArgs: edited}); err != nil {
		t.Fatal(err)
	}
	outcome := <-got
	if outcome.err != nil || outcome.decision.Verdict != ports.VerdictApproved || outcome.decision.Scope != ports.ScopeSession || string(outcome.decision.EditedArgs) != `{"to":"a"}` {
		t.Errorf("%+v", outcome)
	}
	if err := service.Respond("a1", wails.ApprovalResponse{Verdict: "approved"}); err == nil {
		t.Error("answered twice")
	} else if coded, _ := errcode.As(err); coded.Code != errcode.ApprovalNotFound {
		t.Errorf("%v", err)
	}
}

func TestSessionScopeOnlyWhenOffered(t *testing.T) {
	service := wails.NewApprovalService(nil)
	got := make(chan ports.Decision, 1)
	go func() {
		decision, _ := service.Approve(context.Background(), ports.ApprovalRequest{ID: "a", Scopes: []ports.Scope{ports.ScopeOnce}, Reason: ports.ReasonContaminated})
		got <- decision
	}()
	waitPending(t, service, 1)
	_ = service.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "session"})
	if decision := <-got; decision.Scope != ports.ScopeOnce {
		t.Errorf("scope %s on a tainted conversation", decision.Scope)
	}
}

func TestRefusalCarriesTheNote(t *testing.T) {
	service := wails.NewApprovalService(nil)
	got := make(chan ports.Decision, 1)
	go func() {
		decision, _ := service.Approve(context.Background(), ports.ApprovalRequest{ID: "a"})
		got <- decision
	}()
	waitPending(t, service, 1)
	_ = service.Respond("a", wails.ApprovalResponse{Verdict: "rejected", Note: "not to Julien"})
	if decision := <-got; decision.Verdict != ports.VerdictRejected || decision.Note != "not to Julien" {
		t.Errorf("%+v", decision)
	}
}

func TestNoAnswerNoExecution(t *testing.T) {
	service := wails.NewApprovalService(nil)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() {
		decision, err := service.Approve(ctx, ports.ApprovalRequest{ID: "a"})
		if decision.Verdict == ports.VerdictApproved {
			err = errors.New("approved without answer")
		}
		got <- err
	}()
	waitPending(t, service, 1)
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if len(service.Pending()) != 0 {
		t.Error("still pending")
	}
}

// A permission request (ADR 0079): "this conversation" only when offered,
// and the asked permission reaches the dialog.
func TestConversationScopeOnlyWhenOffered(t *testing.T) {
	service := wails.NewApprovalService(nil)
	ask := func(id string, scopes ...ports.Scope) <-chan ports.Decision {
		got := make(chan ports.Decision, 1)
		go func() {
			decision, _ := service.Approve(context.Background(), ports.ApprovalRequest{ID: ports.ApprovalID(id), Scopes: scopes, View: ports.ViewPermission,
				Permission: &ports.PermissionAsk{Tool: "files.write", Level: ports.LevelAuto, Reason: "to save the report",
					Constraints: &ports.Constraints{Folders: []string{"/home/me/Projects"}, Domains: []string{"example.com"}}, AboveCeiling: len(scopes) == 1}})
			got <- decision
		}()
		return got
	}
	offered := ask("a", ports.ScopeOnce, ports.ScopeConversation)
	pending := waitPending(t, service, 1)
	if permission := pending[0].Permission; permission == nil || permission.Tool != "files.write" || permission.Level != "auto" || permission.Reason != "to save the report" ||
		permission.Constraints == nil || permission.Constraints.Folders[0] != "/home/me/Projects" || permission.AboveCeiling ||
		len(permission.Constraints.Domains) != 1 || permission.Constraints.Domains[0] != "example.com" {
		t.Fatalf("permission %+v", pending[0].Permission)
	}
	_ = service.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation"})
	if decision := <-offered; decision.Scope != ports.ScopeConversation {
		t.Errorf("scope %s, expected conversation", decision.Scope)
	}
	withheld := ask("b", ports.ScopeOnce)
	if pending := waitPending(t, service, 1); pending[0].Permission == nil || !pending[0].Permission.AboveCeiling {
		t.Fatalf("permission %+v", pending[0].Permission)
	}
	_ = service.Respond("b", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation"})
	if decision := <-withheld; decision.Scope != ports.ScopeOnce {
		t.Errorf("scope %s when only once is offered", decision.Scope)
	}
	// The "project" scope went with projects (ADR 0086): no request offers
	// it, so an answer naming it is approved once.
	retired := ask("c", ports.ScopeOnce, ports.ScopeConversation)
	waitPending(t, service, 1)
	_ = service.Respond("c", wails.ApprovalResponse{Verdict: "approved", Scope: "project"})
	if decision := <-retired; decision.Verdict != ports.VerdictApproved || decision.Scope != ports.ScopeOnce {
		t.Errorf("decision %+v for the retired project scope", decision)
	}
}

// In a contaminated conversation, "yes, always, even in contaminated
// conversations" reaches the core with where to save it (ADR 0079); a
// clean conversation never sends it.
func TestEvenContaminatedOnlyInAContaminatedConversation(t *testing.T) {
	service := wails.NewApprovalService(nil)
	ask := func(id string, contaminated bool) <-chan ports.Decision {
		got := make(chan ports.Decision, 1)
		go func() {
			decision, _ := service.Approve(context.Background(), ports.ApprovalRequest{ID: ports.ApprovalID(id), Contaminated: contaminated,
				Scopes: []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}})
			got <- decision
		}()
		return got
	}
	tainted := ask("a", true)
	waitPending(t, service, 1)
	_ = service.Respond("a", wails.ApprovalResponse{Verdict: "approved", Scope: "defaults", EvenContaminated: true})
	if decision := <-tainted; decision.Scope != ports.ScopeDefaults || !decision.EvenContaminated {
		t.Errorf("%+v", decision)
	}
	clean := ask("b", false)
	waitPending(t, service, 1)
	_ = service.Respond("b", wails.ApprovalResponse{Verdict: "approved", Scope: "conversation", EvenContaminated: true})
	if decision := <-clean; decision.EvenContaminated {
		t.Errorf("%+v in a clean conversation", decision)
	}
}
