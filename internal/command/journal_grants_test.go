package command_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

// wantGrant checks the grant of the journal's last entry, and its decision.
func (e *env) wantGrant(t *testing.T, decision ports.DecisionKind, want *ports.GrantRecord) ports.JournalEntry {
	t.Helper()
	entry := e.lastEntry(t)
	if entry.Decision != decision {
		t.Fatalf("decision %q, expected %q", entry.Decision, decision)
	}
	if !reflect.DeepEqual(entry.Grant, want) {
		t.Fatalf("grant %+v, expected %+v", entry.Grant, want)
	}
	return entry
}

// An approval "for this session" is journaled with the call it was given
// for; the calls it answers afterwards are journaled as granted (ADR 0079).
func TestJournalSessionGrant(t *testing.T) {
	e := newEnv(t, command.Deps{}, "notes.create", "confirm")
	notes := e.wrap(t, e.handler("notes.create", command.SideEffect, command.Trusted))
	e.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession})
	session := &ports.GrantRecord{Tool: "notes.create", Level: ports.LevelAuto, Scope: ports.ScopeSession}

	execute(t, notes, invIn("c"), `{"path":"a"}`)
	e.wantGrant(t, ports.DecisionApproved, session)
	if res := execute(t, notes, invIn("c"), `{"path":"a"}`); res.Decision != ports.DecisionGranted {
		t.Fatalf("second call: %+v", res)
	}
	e.wantGrant(t, ports.DecisionGranted, session)

	// Approved once: no grant.
	e.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
	execute(t, notes, invIn("d"), `{"path":"a"}`)
	e.wantGrant(t, ports.DecisionApproved, nil)
}

// A permission request is journaled with what was asked, its answer and its
// scope, never the reason; the grant it saved is the entry's.
func TestJournalPermissionRequest(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto")
	r.perms.Set("c", convRules("files.write", "confirm")...)
	write := r.targeted(t, "files.write")

	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"secret plans","constraints":{"folders":[`+quote(abs("home", "me", "Projects"))+`]}}`)
	once := &ports.GrantRecord{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeOnce,
		Constraints: &ports.Constraints{Folders: []string{abs("home", "me", "Projects")}, Outside: ports.LevelConfirm}}
	entry := r.wantGrant(t, ports.DecisionAuto, once)
	if entry.Tool != command.PermissionRequestName || !reflect.DeepEqual(entry.Facts,
		map[string]string{"tool": "files.write", "level": "auto", "status": "granted", "scope": "once"}) {
		t.Fatalf("entry %+v", entry)
	}
	for _, v := range entry.Facts {
		if v == "secret plans" {
			t.Fatal("the reason was journaled")
		}
	}
	// The call it answers is journaled as granted, with the grant.
	execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Projects", "a")))
	r.wantGrant(t, ports.DecisionGranted, once)

	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation})
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	r.wantGrant(t, ports.DecisionAuto, &ports.GrantRecord{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeConversation})
	// The rule saved in the conversation is the conversation's own: auto.
	execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Other", "a")))
	r.wantGrant(t, ports.DecisionAuto, nil)

	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictRejected})
	r.perms.Set("d", convRules("files.write", "confirm")...)
	r.ask(t, invIn("d"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	entry = r.wantGrant(t, ports.DecisionAuto, nil)
	if !reflect.DeepEqual(entry.Facts, map[string]string{"tool": "files.write", "level": "auto", "status": "refused"}) {
		t.Fatalf("facts %+v", entry.Facts)
	}
}

// The dedicated grant of contaminated conversations is journaled where it
// was saved, and the calls it answers as granted.
func TestJournalDedicatedGrant(t *testing.T) {
	r := newRequestEnv(t, true, "notes.create", "confirm")
	notes := r.tool(t, "notes.create", false)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	dedicated := &ports.GrantRecord{Tool: "notes.create", Level: ports.LevelAuto, Scope: ports.ScopeConversation, EvenContaminated: true}

	execute(t, notes, tainted("c"), `{"path":"a"}`)
	r.wantGrant(t, ports.DecisionApproved, dedicated)
	execute(t, notes, invIn("c"), `{"path":"a"}`)
	r.wantGrant(t, ports.DecisionGranted, dedicated)

	// Asked for in a contaminated conversation, for the defaults.
	r.grants.OnDefaults = func(grants []ports.Grant) { r.core.SetPolicy(r.core.Policy().WithGrants(grants)) }
	r.tool(t, "files.write", false)
	r.perms.Set("d", convRules("files.write", "confirm")...)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	r.ask(t, tainted("d"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	r.wantGrant(t, ports.DecisionAuto, &ports.GrantRecord{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeDefaults, EvenContaminated: true})
}

// Incognito with the audit switch in effect: neither a request nor a call
// on a grant is journaled (ADR 0036).
func TestJournalGrantsIncognito(t *testing.T) {
	inc := incognitotest.New()
	inc.Set(true, ports.IncognitoSettings{AuditLog: true})
	r := newRequestEnvWith(t, command.Deps{Incognito: inc}, true, "files.write", "auto")
	r.perms.Set("c", convRules("files.write", "confirm")...)
	write := r.tool(t, "files.write", false)
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
	if _, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`); a.Status != command.RequestGranted {
		t.Fatalf("answer %+v", a)
	}
	if res := execute(t, write, invIn("c"), `{"path":"a"}`); res.Decision != ports.DecisionGranted {
		t.Fatalf("call %+v", res)
	}
	if got := r.journal.Entries(); len(got) != 0 {
		t.Fatalf("journaled under incognito: %+v", got)
	}
}

// A grant saved before the call fails is live: it is journaled with the
// failed call. "Always, even in contaminated conversations" saves the
// conversation's rule first, so a dedicated grant that cannot be saved
// leaves only the rule.
func TestJournalGrantSavedBeforeAFailure(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "auto")
	r.perms.Set("c", convRules("files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.grants.ContaminatedErr = errors.New("disk full")
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeDefaults, EvenContaminated: true})
	if res, _ := r.ask(t, tainted("c"), `{"tool":"files.write","level":"auto","reason":"r"}`); res.Status != command.StatusFailed {
		t.Fatalf("result %+v", res)
	}
	entry := r.lastEntry(t)
	want := &ports.GrantRecord{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeConversation}
	if entry.Outcome != ports.OutcomeError || !reflect.DeepEqual(entry.Grant, want) {
		t.Fatalf("entry %+v, grant %+v", entry, entry.Grant)
	}
	if len(r.grants.Saved) != 0 {
		t.Fatalf("dedicated grants saved %+v", r.grants.Saved)
	}

	// Nothing saved: no grant journaled.
	r.grants.Err = errors.New("disk full")
	r.perms.Set("d", convRules("files.write", "confirm")...)
	r.ask(t, tainted("d"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	if g := r.lastEntry(t).Grant; g != nil {
		t.Fatalf("grant %+v journaled, nothing was saved", g)
	}
}

// A project's rule is live for all its conversations as soon as it is
// saved: it is journaled even when the conversation's own save then fails.
func TestJournalProjectRuleSavedBeforeAFailure(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p"}, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.grants.RuleErr = errors.New("disk full")
	r.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject})
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`); res.Status != command.StatusFailed {
		t.Fatalf("result %+v", res)
	}
	entry := r.lastEntry(t)
	want := &ports.GrantRecord{Tool: "files.write", Level: ports.LevelAuto, Scope: ports.ScopeProject}
	if entry.Outcome != ports.OutcomeError || !reflect.DeepEqual(entry.Grant, want) {
		t.Fatalf("entry %+v, grant %+v", entry, entry.Grant)
	}
}

// The name of an unknown tool is the model's text: it is not journaled.
func TestJournalUnknownToolName(t *testing.T) {
	r := newRequestEnv(t, true)
	r.ask(t, invIn("c"), `{"tool":"secret.plans","level":"auto","reason":"r"}`)
	if facts := r.lastEntry(t).Facts; !reflect.DeepEqual(facts, map[string]string{"level": "auto", "status": "unknown_tool"}) {
		t.Fatalf("facts %+v", facts)
	}
	long := strings.Repeat("a", 125) + ".bcd"
	if res, _ := r.ask(t, invIn("c"), `{"tool":"`+long+`","level":"auto","reason":"r"}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("a tool name over 128 characters: %+v", res)
	}
}

// A dedicated grant saved from a tool call's dialog carries its rule's
// constraints (policy.GrantBounds): the journal records them, on the call
// that saved it and on the calls it answers.
func TestJournalDedicatedGrantBounds(t *testing.T) {
	perms := &commandtest.Permissions{}
	p, err := policy.New([]ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Folders: []string{abs("home", "me")}, Outside: ports.LevelConfirm}}})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, command.Deps{Permissions: perms, Grants: &commandtest.Grants{Perms: perms}}, "*", "confirm")
	e.core.SetPolicy(p)
	write := e.wrap(t, commandtest.Targeted{Handler: e.handler("files.write", command.SideEffect, command.Trusted)})
	e.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation, EvenContaminated: true})
	for i, decision := range []ports.DecisionKind{ports.DecisionApproved, ports.DecisionGranted} {
		execute(t, write, tainted("c"), pathArgs(abs("home", "me", "a")))
		entry := e.lastEntry(t)
		g := entry.Grant
		if entry.Decision != decision || g == nil || g.Scope != ports.ScopeConversation || !g.EvenContaminated ||
			g.Constraints == nil || !reflect.DeepEqual(g.Constraints.Folders, []string{abs("home", "me")}) {
			t.Fatalf("call %d: decision %q, grant %+v", i, entry.Decision, g)
		}
	}
}
