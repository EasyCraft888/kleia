package command_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// convEnv is a core whose conversations may hold rules of their own.
func convEnv(t *testing.T, rules ...string) (*env, *commandtest.Permissions) {
	t.Helper()
	perms := &commandtest.Permissions{}
	return newEnv(t, command.Deps{Permissions: perms}, rules...), perms
}

func invIn(conv ports.ConversationID) command.Invocation {
	return command.Invocation{Conversation: conv, Chain: agentChain}
}

func TestAConversationForbidsAToolTheUserAllows(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	perms.Set("locked", commandtest.Rules("notes.*", "auto", "notes.delete", "forbidden")...)
	cmd := e.wrap(t, e.handler("notes.delete", command.SideEffect, command.Trusted))

	if res := execute(t, cmd, invIn("locked"), `{"path":"a"}`); res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden {
		t.Fatalf("locked: %+v", res)
	}
	if res := execute(t, cmd, invIn("other"), `{"path":"a"}`); res.Status != command.StatusSuccess || res.Decision != ports.DecisionAuto {
		t.Fatalf("other conversation: %+v", res)
	}
	if !cmd.Forbidden(context.Background(), "locked") || cmd.Forbidden(context.Background(), "other") || cmd.Forbidden(context.Background(), "") {
		t.Error("Forbidden does not follow the conversation")
	}
	entries := e.journal.Entries()
	if len(entries) != 2 || entries[0].Decision != ports.DecisionForbidden || entries[0].Outcome != ports.OutcomeNotRun {
		t.Errorf("journal %+v", entries)
	}
}

func TestAToolForbiddenByTheUserStaysForbiddenInAnyConversation(t *testing.T) {
	e, perms := convEnv(t, "email.send", "forbidden")
	// A stored row the save check would have refused.
	perms.Set("edited", commandtest.Rules("email.send", "auto", "*", "auto")...)
	cmd := e.wrap(t, e.handler("email.send", command.SideEffect, command.Trusted))
	res := execute(t, cmd, invIn("edited"), `{"path":"a"}`)
	if res.Status != command.StatusForbidden || len(e.approver.Requests()) != 0 {
		t.Fatalf("result %+v, %d approvals", res, len(e.approver.Requests()))
	}
	if !cmd.Forbidden(context.Background(), "edited") {
		t.Error("offered in the edited conversation")
	}
}

// A conversation's rule looser than the user's is clamped: the tool still
// asks.
func TestALooserConversationRuleIsClamped(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "confirm")
	perms.Set("loose", commandtest.Rules("notes.*", "auto")...)
	cmd := e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted))
	res := execute(t, cmd, invIn("loose"), `{"path":"a"}`)
	if res.Decision != ports.DecisionApproved || len(e.approver.Requests()) != 1 {
		t.Fatalf("result %+v", res)
	}
	if got := e.approver.Requests()[0].Reason; got != ports.ReasonPolicy {
		t.Errorf("reason %s", got)
	}
}

func TestNoConversationOrNoRulesFollowsTheUser(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	cmd := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
	for _, conv := range []ports.ConversationID{"", "before-e26"} {
		if res := execute(t, cmd, invIn(conv), `{"path":"a"}`); res.Decision != ports.DecisionAuto {
			t.Errorf("%q: %+v", conv, res)
		}
	}
	if got := perms.Reads(); got != 1 {
		t.Errorf("%d lookups, want 1: none without a conversation", got)
	}
}

func TestAnUnreadableConversationRefusesTheCall(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	perms.Err = errors.New("database is locked")
	h := e.handler("notes.read", command.ReadOnly, command.Trusted)
	cmd := e.wrap(t, h)
	res := execute(t, cmd, invIn("conv-1"), `{"path":"a"}`)
	if res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden ||
		res.Error == nil || res.Error.Code != errcode.CommandConversationSettingsUnavailable {
		t.Fatalf("result %+v", res)
	}
	if len(h.Calls()) != 0 || len(e.approver.Requests()) != 0 {
		t.Error("the call went on")
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionForbidden || entry.Outcome != ports.OutcomeNotRun || entry.Conversation != "conv-1" {
		t.Errorf("journal %+v", entry)
	}
	// Listing falls back to the user's rules; the call is still refused.
	if cmd.Forbidden(context.Background(), "conv-1") {
		t.Error("listing did not fall back to the user's rules")
	}
	// Without a conversation, nothing is looked up.
	if res := execute(t, cmd, invIn(""), `{"path":"a"}`); res.Status != command.StatusSuccess {
		t.Errorf("no conversation: %+v", res)
	}
}

func TestAnUnreadableConversationCancelledIsCancelled(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	perms.Err = context.Canceled
	cmd := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := cmd.Execute(ctx, invIn("conv-1"), []byte(`{"path":"a"}`))
	if res.Status != command.StatusCancelled || !errors.Is(err, context.Canceled) {
		t.Fatalf("result %+v, %v", res, err)
	}
}

// Invalid stored rules are never guessed either.
func TestInvalidStoredRulesRefuseTheCall(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	perms.Set("broken", commandtest.Rules("x*y", "auto")...)
	cmd := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
	res := execute(t, cmd, invIn("broken"), `{"path":"a"}`)
	if res.Status != command.StatusForbidden || res.Error == nil || res.Error.Code != errcode.CommandConversationSettingsUnavailable {
		t.Fatalf("result %+v", res)
	}
}

func TestTaintAndOnceOnlyUnderAConversationsRules(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto", "mail.send", "confirm")
	perms.Set("conv-1", commandtest.Rules("notes.*", "auto", "mail.send", "confirm")...)
	create := e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted))
	tainted := command.Invocation{Conversation: "conv-1", Chain: agentChain, Contaminated: true}
	if res := execute(t, create, tainted, `{"path":"a"}`); res.Decision != ports.DecisionApproved {
		t.Fatalf("tainted side effect ran without asking: %+v", res)
	}
	if req := e.approver.Requests()[0]; req.Reason != ports.ReasonContaminated || !req.Contaminated {
		t.Errorf("request %+v", req)
	}
	h := e.handler("mail.send", command.SideEffect, command.Trusted)
	h.OnceOnly = true
	send := e.wrap(t, h)
	execute(t, send, invIn("conv-1"), `{"path":"a"}`)
	reqs := e.approver.Requests()
	if got := reqs[len(reqs)-1].Scopes; !slices.Equal(got, []ports.Scope{ports.ScopeOnce}) {
		t.Errorf("once-only scopes %v", got)
	}
}

func TestForgetConversationForgetsItsGrantsOnly(t *testing.T) {
	e, _ := convEnv(t, "notes.*", "confirm")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}, nil
	}
	cmd := e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted))
	for _, conv := range []ports.ConversationID{"a", "b", "a", "b"} {
		execute(t, cmd, invIn(conv), `{"path":"x"}`)
	}
	if n := len(e.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals before forgetting, want 2", n)
	}
	e.core.ForgetConversation("a")
	execute(t, cmd, invIn("a"), `{"path":"x"}`)
	execute(t, cmd, invIn("b"), `{"path":"x"}`)
	reqs := e.approver.Requests()
	if len(reqs) != 3 || reqs[2].Conversation != "a" {
		t.Errorf("approvals %d, last %+v", len(reqs), reqs[len(reqs)-1])
	}
}

func TestAllowedReadsTheConversationOncePerCore(t *testing.T) {
	e, perms := convEnv(t, "notes.*", "auto")
	perms.Set("locked", commandtest.Rules("notes.delete", "forbidden", "notes.*", "auto")...)
	cmds := []*command.Command{
		e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted)),
		e.wrap(t, e.handler("notes.delete", command.SideEffect, command.Trusted)),
		{},
		e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted)),
	}
	got := command.Allowed(context.Background(), "locked", cmds)
	if len(got) != 2 || got[0].Name() != "notes.read" || got[1].Name() != "notes.create" {
		t.Errorf("allowed %v", got)
	}
	if n := perms.Reads(); n != 1 {
		t.Errorf("%d lookups, want 1", n)
	}
	var zero command.Command
	if !zero.Forbidden(context.Background(), "") {
		t.Error("an invalid command is offered")
	}
}
