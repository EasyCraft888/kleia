package agent_test

import (
	"context"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
)

// explainerFunc adapts a func to agent.Explainer.
type explainerFunc func(ctx context.Context, req ports.ApprovalRequest) (string, bool)

func (explainerFunc) Explains(req ports.ApprovalRequest) bool { return req.Details["command"] != "" }

func (f explainerFunc) Explain(ctx context.Context, req ports.ApprovalRequest) (string, bool) {
	return f(ctx, req)
}

func explainedRequest() ports.ApprovalRequest {
	return ports.ApprovalRequest{ID: "a1", Tool: "demo.run", Conversation: "c", Details: map[string]string{"command": "ls"}}
}

func TestTheSummaryComesBetweenTheRequestAndTheAnswer(t *testing.T) {
	rec := &recorder{}
	explained := make(chan struct{})
	sink := func(conv ports.ConversationID, e agent.Event) {
		rec.sink(conv, e)
		if _, ok := e.(agent.ApprovalExplained); ok {
			close(explained)
		}
	}
	hub := agent.NewHub(sink).Explaining(explainerFunc(func(context.Context, ports.ApprovalRequest) (string, bool) {
		return "Lists the files.", true
	}))
	approver := &commandtest.Approver{Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		<-explained // the user reads the summary, then approves
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
	}}
	if _, err := hub.Approver(approver).Approve(context.Background(), explainedRequest()); err != nil {
		t.Fatal(err)
	}
	want := []string{"approval:demo.run", "explained:Lists the files.", "resolved:approved"}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestAnAnswerBeforeTheSummaryCancelsIt(t *testing.T) {
	rec := &recorder{}
	cancelled := make(chan struct{})
	hub := agent.NewHub(rec.sink).Explaining(explainerFunc(func(ctx context.Context, _ ports.ApprovalRequest) (string, bool) {
		<-ctx.Done()
		close(cancelled)
		return "too late", true
	}))
	if _, err := hub.Approver(&commandtest.Approver{}).Approve(context.Background(), explainedRequest()); err != nil {
		t.Fatal(err)
	}
	<-cancelled
	want := []string{"approval:demo.run", "resolved:approved"}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestAFailedSummaryEndsEmpty(t *testing.T) {
	rec := &recorder{}
	failed := make(chan struct{})
	sink := func(conv ports.ConversationID, e agent.Event) {
		rec.sink(conv, e)
		if _, ok := e.(agent.ApprovalExplained); ok {
			close(failed)
		}
	}
	hub := agent.NewHub(sink).Explaining(explainerFunc(func(context.Context, ports.ApprovalRequest) (string, bool) {
		return "ignored", false
	}))
	approver := &commandtest.Approver{Decide: func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		<-failed
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil
	}}
	if _, err := hub.Approver(approver).Approve(context.Background(), explainedRequest()); err != nil {
		t.Fatal(err)
	}
	want := []string{"approval:demo.run", "explained:", "resolved:approved"}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}

func TestARequestWithoutCommandIsNotExplained(t *testing.T) {
	rec := &recorder{}
	var requested agent.ApprovalRequested
	sink := func(conv ports.ConversationID, e agent.Event) {
		rec.sink(conv, e)
		if r, ok := e.(agent.ApprovalRequested); ok {
			requested = r
		}
	}
	hub := agent.NewHub(sink).Explaining(explainerFunc(func(context.Context, ports.ApprovalRequest) (string, bool) {
		panic("explained a request without command")
	}))
	req := explainedRequest()
	req.Details = nil
	if _, err := hub.Approver(&commandtest.Approver{}).Approve(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if requested.Explaining {
		t.Fatal("announced a summary")
	}
	want := []string{"approval:demo.run", "resolved:approved"}
	if got := rec.kinds(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
}
