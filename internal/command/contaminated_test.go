package command_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func tainted(conv ports.ConversationID) command.Invocation {
	i := invIn(conv)
	i.Contaminated = true
	return i
}

func answering(d ports.Decision) func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
	return func(context.Context, ports.ApprovalRequest) (ports.Decision, error) { return d, nil }
}

// "Yes, always, even in contaminated conversations" (ADR 0079): offered in
// a contaminated conversation, saved where the user chose, it then answers
// every call of the tool, contaminated or not.
func TestEvenContaminatedGrantForTheConversation(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto", "notes.create", "confirm")
	write := r.tool(t, "files.write", false)
	notes := r.tool(t, "notes.create", false)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})

	if res := execute(t, write, tainted("c"), `{"path":"a"}`); res.Status != command.StatusSuccess {
		t.Fatalf("first call: %+v", res)
	}
	req := r.approver.Requests()[0]
	if !req.Contaminated || !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}) {
		t.Fatalf("request %+v", req)
	}
	execute(t, write, tainted("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 1 {
		t.Fatalf("%d approvals: the conversation's grant did not apply", n)
	}
	// Another conversation does not hold it.
	execute(t, write, tainted("d"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals: the grant crossed conversations", n)
	}
	// It applies in a clean conversation too, to a call set to confirm.
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	execute(t, notes, tainted("e"), `{"path":"a"}`)
	execute(t, notes, invIn("e"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 3 {
		t.Fatalf("%d approvals: the grant did not apply in the clean conversation", n)
	}
}

func TestEvenContaminatedGrantForTheDefaults(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto")
	write := r.tool(t, "files.write", false)
	r.grants.OnDefaults = func(grants []ports.Grant) { r.core.SetPolicy(r.core.Policy().WithGrants(grants)) }
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	execute(t, write, tainted("c"), `{"path":"a"}`)
	execute(t, write, tainted("d"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 1 || len(r.grants.Saved) != 1 {
		t.Fatalf("%d approvals, saved %+v", n, r.grants.Saved)
	}
	// A conversation whose own rules made the tool stricter than the
	// ceiling keeps asking.
	r.perms.Set("strict", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm})
	execute(t, write, tainted("strict"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals: the conversation's restriction must win", n)
	}
}

func TestEvenContaminatedNeedsTheAnswer(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto")
	write := r.tool(t, "files.write", false)
	// A scope without the answer "even contaminated" grants nothing.
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation})
	execute(t, write, tainted("c"), `{"path":"a"}`)
	execute(t, write, tainted("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals", n)
	}
}

func TestEvenContaminatedGrantUnsaved(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto")
	write := r.tool(t, "files.write", false)
	r.grants.Err = errors.New("disk full")
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	res := execute(t, write, tainted("c"), `{"path":"a"}`)
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.CommandGrantUnsaved || res.Output.Text != "" {
		t.Fatalf("%+v", res)
	}
	if len(r.log.Steps()) != 0 && slices.Contains(r.log.Steps(), "run") {
		t.Fatal("the call ran on a grant that was not saved")
	}
}

func TestOnceOnlyToolNeverGranted(t *testing.T) {
	r := newRequestEnv(t, true, "mail.send", "confirm")
	send := r.tool(t, "mail.send", true)
	r.perms.SetGrants("c", ports.Grant{Tool: "mail.send"})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	execute(t, send, tainted("c"), `{"path":"a"}`)
	execute(t, send, invIn("c"), `{"path":"a"}`)
	reqs := r.approver.Requests()
	if len(reqs) != 2 || !slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("%+v", reqs)
	}
}

func TestStrictRuleHidesAlwaysButKeepsTheGrants(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto", "notes.create", "auto")
	write := r.tool(t, "files.write", false)
	notes := r.tool(t, "notes.create", false)
	p, err := r.core.Policy().WithContamination(ports.ContaminationSettings{StrictSession: true})
	if err != nil {
		t.Fatal(err)
	}
	r.core.SetPolicy(p.WithGrants([]ports.Grant{{Tool: "notes.create"}}))
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved})
	execute(t, write, tainted("c"), `{"path":"a"}`)
	execute(t, notes, tainted("c"), `{"path":"a"}`)
	reqs := r.approver.Requests()
	if len(reqs) != 1 || !slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("%+v", reqs)
	}
}

// A permissions.request in a contaminated conversation: "always" saves the
// grant and the rule (ADR 0079).
func TestPermissionRequestInAContaminatedConversation(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto", "notes.create", "confirm")
	write := r.tool(t, "files.write", false)
	r.tool(t, "notes.create", false)
	r.perms.Set("c", ports.PermissionRule{Pattern: command.PermissionRequestName, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	_, a := r.ask(t, tainted("c"), `{"tool":"files.write","level":"auto","reason":"the report"}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeConversation {
		t.Fatalf("%+v", a)
	}
	if req := r.approver.Requests()[0]; !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}) {
		t.Fatalf("%+v", req.Scopes)
	}
	rules, _, _ := r.perms.Rules(context.Background(), "c")
	if !slices.ContainsFunc(rules, func(x ports.PermissionRule) bool { return x.Pattern == "files.write" && x.Level == ports.LevelAuto }) {
		t.Fatalf("rule not saved: %+v", rules)
	}
	execute(t, write, tainted("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 1 {
		t.Fatalf("%d approvals", n)
	}
	// Granted already: answered without a dialog.
	if _, a := r.ask(t, tainted("c"), `{"tool":"files.write","level":"auto","reason":"again"}`); a.Status != command.RequestAlreadyAllowed {
		t.Fatalf("%+v", a)
	}
	// Above the ceiling: once, or a grant of the defaults, never the
	// conversation's rule.
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	_, a = r.ask(t, tainted("c"), `{"tool":"notes.create","level":"auto","reason":"notes"}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeDefaults || len(r.grants.Saved) != 1 {
		t.Fatalf("%+v %+v", a, r.grants.Saved)
	}
	if req := r.approver.Requests()[len(r.approver.Requests())-1]; !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeDefaults}) {
		t.Fatalf("%+v", req.Scopes)
	}
	// Answered "yes, this time": once.
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
	if _, a := r.ask(t, tainted("x"), `{"tool":"files.write","level":"auto","reason":"once"}`); a.Scope != ports.ScopeOnce {
		t.Fatalf("%+v", a)
	}
	// The saving fails: nothing is granted.
	r.grants.Err = errors.New("disk full")
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	if res, _ := r.ask(t, tainted("y"), `{"tool":"files.write","level":"auto","reason":"fails"}`); res.Status != command.StatusFailed {
		t.Fatalf("%+v", res)
	}
}

func TestPermissionRequestContaminatedStrictOrOnceOnly(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto", "mail.send", "confirm")
	r.tool(t, "files.write", false)
	r.tool(t, "mail.send", true)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictRejected})
	r.ask(t, tainted("c"), `{"tool":"mail.send","level":"confirm","reason":"x"}`)
	// mail.send already confirm: already allowed without a dialog.
	p, err := r.core.Policy().WithContamination(ports.ContaminationSettings{StrictSession: true})
	if err != nil {
		t.Fatal(err)
	}
	r.core.SetPolicy(p)
	r.ask(t, tainted("c"), `{"tool":"files.write","level":"auto","reason":"x"}`)
	reqs := r.approver.Requests()
	if len(reqs) != 1 || !slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("%+v", reqs)
	}
}

// Saving only a dedicated grant to the defaults keeps the session
// approvals of every conversation.
func TestSetPolicyKeepsSessionGrantsWhenOnlyGrantsChange(t *testing.T) {
	r := newRequestEnv(t, true, "notes.create", "confirm")
	notes := r.tool(t, "notes.create", false)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession})
	execute(t, notes, invIn("c"), `{"path":"a"}`)
	r.core.SetPolicy(r.core.Policy().WithGrants([]ports.Grant{{Tool: "files.write"}}))
	execute(t, notes, invIn("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 1 {
		t.Fatalf("%d approvals: the session approval was forgotten", n)
	}
}

func TestAConversationGrantAppliesInACleanConversation(t *testing.T) {
	r := newRequestEnv(t, true, "notes.create", "confirm")
	notes := r.tool(t, "notes.create", false)
	r.perms.SetGrants("c", ports.Grant{Tool: "notes.create"})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved})
	execute(t, notes, invIn("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 0 {
		t.Fatalf("%d approvals: the conversation's grant did not apply", n)
	}
}

// A request at confirm never makes a dedicated grant: "this time" and
// "this conversation", the rule asking at each call anyway (ADR 0079).
func TestConfirmRequestInAContaminatedConversation(t *testing.T) {
	r := newRequestEnv(t, true, "notes.create", "confirm")
	notes := r.tool(t, "notes.create", false)
	r.perms.Set("c", ports.PermissionRule{Pattern: command.PermissionRequestName, Level: ports.LevelAuto},
		ports.PermissionRule{Pattern: "notes.create", Level: ports.LevelForbidden})
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation})
	_, a := r.ask(t, tainted("c"), `{"tool":"notes.create","level":"confirm","reason":"notes"}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeConversation {
		t.Fatalf("%+v", a)
	}
	if req := r.approver.Requests()[0]; !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeConversation}) {
		t.Fatalf("%+v", req.Scopes)
	}
	if g, _ := r.perms.ContaminatedGrants(context.Background(), "c"); len(g) != 0 || len(r.grants.Saved) != 0 {
		t.Fatalf("a grant was saved: %+v %+v", g, r.grants.Saved)
	}
	execute(t, notes, tainted("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals: the call must ask", n)
	}
}

// An incognito conversation is never offered the user's defaults.
func TestIncognitoNeverOffersTheDefaults(t *testing.T) {
	perms := &commandtest.Permissions{}
	grants := &commandtest.Grants{Perms: perms}
	e := newEnv(t, command.Deps{Permissions: perms, Grants: grants,
		IsIncognito: func(id ports.ConversationID) bool { return id == "secret" }}, "notes.create", "confirm")
	notes := e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted))
	execute(t, notes, tainted("secret"), `{"path":"a"}`)
	execute(t, notes, tainted("open"), `{"path":"a"}`)
	reqs := e.approver.Requests()
	if !slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation}) ||
		!slices.Equal(reqs[1].Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}) {
		t.Fatalf("%v / %v", reqs[0].Scopes, reqs[1].Scopes)
	}
}

// Outside its rule's constraints, "yes, this time" only; inside them, the
// grant saved carries the rule's constraints.
func TestDedicatedGrantKeepsTheRulesBounds(t *testing.T) {
	perms := &commandtest.Permissions{}
	grants := &commandtest.Grants{Perms: perms}
	p, err := policy.New([]ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Folders: []string{abs("home", "me")}, Outside: ports.LevelConfirm}}})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, command.Deps{Permissions: perms, Grants: grants}, "*", "confirm")
	e.core.SetPolicy(p)
	write := e.wrap(t, commandtest.Targeted{Handler: e.handler("files.write", command.SideEffect, command.Trusted)})
	e.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	execute(t, write, tainted("c"), pathArgs(abs("etc", "a")))
	if req := e.approver.Requests()[0]; req.Reason != ports.ReasonConstraint || !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("outside: %+v %v", req.Reason, req.Scopes)
	}
	if g, _ := perms.ContaminatedGrants(context.Background(), "c"); len(g) != 0 {
		t.Fatalf("a grant from outside the constraints: %+v", g)
	}
	execute(t, write, tainted("c"), pathArgs(abs("home", "me", "a")))
	g, _ := perms.ContaminatedGrants(context.Background(), "c")
	if len(g) != 1 || g[0].Constraints == nil || g[0].Constraints.Folders[0] != abs("home", "me") {
		t.Fatalf("saved %+v", g)
	}
	// Inside: covered; outside: asks again.
	execute(t, write, tainted("c"), pathArgs(abs("home", "me", "a")))
	execute(t, write, tainted("c"), pathArgs(abs("etc", "a")))
	if n := len(e.approver.Requests()); n != 3 {
		t.Fatalf("%d approvals", n)
	}
}
