package command_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

var agentChain = []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}}

func inv() command.Invocation {
	return command.Invocation{Conversation: "conv-1", Chain: agentChain}
}

// handler crée un handler espion qui note son exécution dans le log.
func (e *env) handler(name string, impact command.Impact, trust command.Trust) *commandtest.Handler {
	h := commandtest.NewHandler(name)
	h.Impact, h.Trust = impact, trust
	h.Schema = pathSchema
	h.OnRun = func() { e.log.Add("run") }
	return h
}

func execute(t *testing.T, cmd *command.Command, i command.Invocation, args string) command.Result {
	t.Helper()
	res, err := cmd.Execute(context.Background(), i, json.RawMessage(args))
	if err != nil {
		t.Fatalf("erreur inattendue : %v", err)
	}
	return res
}

func (e *env) lastEntry(t *testing.T) ports.JournalEntry {
	t.Helper()
	entries := e.journal.Entries()
	if len(entries) == 0 {
		t.Fatal("aucune entrée de journal")
	}
	return entries[len(entries)-1]
}

func TestStepsRunInOrder(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "confirm")
	cmd := e.wrap(t, e.handler("files.delete", command.SideEffect, command.Trusted))

	res := execute(t, cmd, inv(), `{"path":"a.txt"}`)
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionApproved {
		t.Fatalf("résultat = %+v", res)
	}
	if got, want := e.log.Steps(), []string{"approve", "run", "journal"}; !slices.Equal(got, want) {
		t.Errorf("étapes = %v, attendu %v", got, want)
	}
	entry := e.lastEntry(t)
	if entry.Tool != "files.delete" || entry.Decision != ports.DecisionApproved || entry.Outcome != ports.OutcomeSuccess ||
		entry.Conversation != "conv-1" || !slices.Equal(entry.Chain, agentChain) || entry.ArgsDigest != sha(`{"path":"a.txt"}`) {
		t.Errorf("entrée de journal = %+v", entry)
	}
}

func TestInvalidArgsStopBeforePolicy(t *testing.T) {
	// L'outil est interdit, mais la validation des arguments passe avant.
	e := newEnv(t, command.Deps{}, "files.delete", "forbidden")
	cmd := e.wrap(t, e.handler("files.delete", command.SideEffect, command.Trusted))

	res := execute(t, cmd, inv(), `{"path":3}`)
	if res.Status != command.StatusInvalidArgs {
		t.Fatalf("statut = %s", res.Status)
	}
	if got := e.log.Steps(); !slices.Equal(got, []string{"journal"}) {
		t.Errorf("étapes = %v : seul le journal doit être écrit", got)
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionNone || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestForbiddenRefusedAndJournaled(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.*", "forbidden")
	cmd := e.wrap(t, e.handler("files.delete", command.SideEffect, command.Trusted))

	res := execute(t, cmd, inv(), `{"path":"a"}`)
	if res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden {
		t.Fatalf("résultat = %+v", res)
	}
	if got := e.log.Steps(); !slices.Equal(got, []string{"journal"}) {
		t.Errorf("étapes = %v", got)
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionForbidden || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestRejectionReturnsNote(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictRejected, Note: "pas à ce destinataire"}, nil
	}
	cmd := e.wrap(t, e.handler("email.send", command.SideEffect, command.Trusted))

	res := execute(t, cmd, inv(), `{"path":"a"}`)
	if res.Status != command.StatusRejected || !strings.Contains(res.Note, "pas à ce destinataire") {
		t.Fatalf("résultat = %+v", res)
	}
	if !strings.Contains(res.Text(), "pas à ce destinataire") {
		t.Errorf("la note n'est pas transmise au modèle : %q", res.Text())
	}
	if got := e.log.Steps(); !slices.Equal(got, []string{"approve", "journal"}) {
		t.Errorf("étapes = %v", got)
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionRejected || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestNoAnswerMeansRejection(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{}, errors.New("fenêtre fermée")
	}
	h := e.handler("email.send", command.SideEffect, command.Trusted)
	res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
	if res.Status != command.StatusRejected || len(h.Calls()) != 0 {
		t.Fatalf("résultat = %+v, appels = %d", res, len(h.Calls()))
	}

	// Une décision vide (ni approuvée ni refusée) vaut refus.
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{}, nil
	}
	res = execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
	if res.Status != command.StatusRejected || len(h.Calls()) != 0 {
		t.Fatalf("décision vide : %+v", res)
	}
}

func TestEditedArgsAreRevalidated(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	h := e.handler("email.send", command.SideEffect, command.Trusted)
	cmd := e.wrap(t, h)

	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: json.RawMessage(`{"path":"b.txt"}`)}, nil
	}
	if res := execute(t, cmd, inv(), `{"path":"a.txt"}`); res.Status != command.StatusSuccess {
		t.Fatalf("résultat = %+v", res)
	}
	if calls := h.Calls(); len(calls) != 1 || string(calls[0]) != `{"path":"b.txt"}` {
		t.Fatalf("le handler doit recevoir la version modifiée : %s", calls)
	}

	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: json.RawMessage(`{"path":""}`)}, nil
	}
	res := execute(t, cmd, inv(), `{"path":"a.txt"}`)
	if res.Status != command.StatusInvalidArgs || len(h.Calls()) != 1 {
		t.Fatalf("arguments modifiés invalides exécutés : %+v", res)
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionApproved || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestApprovalRequestContent(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "confirm")
	h := e.handler("files.delete", command.SideEffect, command.Trusted)
	cmd := e.wrap(t, h)
	chain := []ports.Caller{{Kind: ports.CallerAgent, ID: "agent"}, {Kind: ports.CallerPlugin, ID: "docker"}}

	execute(t, cmd, command.Invocation{Conversation: "c", Chain: chain}, `{"path":"a"}`)
	reqs := e.approver.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d demandes", len(reqs))
	}
	req := reqs[0]
	if req.ID == "" || req.Tool != "files.delete" || req.Conversation != "c" || !slices.Equal(req.Chain, chain) ||
		req.Reason != ports.ReasonPolicy || !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeSession}) ||
		string(req.Args) != `{"path":"a"}` {
		t.Errorf("demande = %+v", req)
	}
}

func TestContaminatedSessionConfirmsSideEffects(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.*", "auto")
	write := e.wrap(t, e.handler("files.write", command.SideEffect, command.Trusted))
	read := e.wrap(t, e.handler("files.read", command.ReadOnly, command.Trusted))
	contaminated := inv()
	contaminated.Contaminated = true

	if res := execute(t, read, contaminated, `{"path":"a"}`); res.Decision != ports.DecisionAuto {
		t.Errorf("lecture en session contaminée : %+v", res)
	}
	if res := execute(t, write, contaminated, `{"path":"a"}`); res.Decision != ports.DecisionApproved {
		t.Errorf("écriture en session contaminée : %+v", res)
	}
	reqs := e.approver.Requests()
	if len(reqs) != 1 || reqs[0].Reason != ports.ReasonContaminated || !slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Errorf("demandes = %+v", reqs)
	}
}

func TestSessionScope(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "confirm")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}, nil
	}
	cmd := e.wrap(t, e.handler("files.delete", command.SideEffect, command.Trusted))

	execute(t, cmd, inv(), `{"path":"a"}`)
	execute(t, cmd, inv(), `{"path":"b"}`)
	if n := len(e.approver.Requests()); n != 1 {
		t.Fatalf("approbation « session » ignorée : %d demandes", n)
	}

	other := inv()
	other.Conversation = "conv-2"
	execute(t, cmd, other, `{"path":"a"}`)
	if n := len(e.approver.Requests()); n != 2 {
		t.Fatalf("approbation valable dans une autre conversation : %d demandes", n)
	}

	contaminated := inv()
	contaminated.Contaminated = true
	execute(t, cmd, contaminated, `{"path":"a"}`)
	if n := len(e.approver.Requests()); n != 3 {
		t.Fatalf("approbation « session » appliquée en session contaminée : %d demandes", n)
	}

	p, _ := policy.New([]ports.PermissionRule{{Pattern: "files.delete", Level: ports.LevelConfirm}})
	e.core.SetPolicy(p)
	execute(t, cmd, inv(), `{"path":"a"}`)
	if n := len(e.approver.Requests()); n != 4 {
		t.Fatalf("approbations conservées après changement de politique : %d demandes", n)
	}
}

func TestContaminatedSessionNeverGrantsSession(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.write", "auto")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}, nil
	}
	cmd := e.wrap(t, e.handler("files.write", command.SideEffect, command.Trusted))
	contaminated := inv()
	contaminated.Contaminated = true
	execute(t, cmd, contaminated, `{"path":"a"}`)
	execute(t, cmd, contaminated, `{"path":"a"}`)
	if n := len(e.approver.Requests()); n != 2 {
		t.Fatalf("portée « session » acceptée en session contaminée : %d demandes", n)
	}
}

func TestTimeout(t *testing.T) {
	e := newEnv(t, command.Deps{Timeout: 50 * time.Millisecond}, "*", "auto")
	h := e.handler("slow.run", command.ReadOnly, command.Trusted)
	release := make(chan struct{})
	defer close(release)
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		<-release // ignore son contexte
		return command.Output{}, nil
	}
	start := time.Now()
	res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
	if res.Status != command.StatusTimeout {
		t.Fatalf("statut = %s", res.Status)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("délai non respecté : %s", elapsed)
	}
	if entry := e.lastEntry(t); entry.Outcome != ports.OutcomeTimeout {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestCancellationDuringRun(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	h := e.handler("slow.run", command.ReadOnly, command.Untrusted)
	ctx, cancel := context.WithCancel(context.Background())
	h.Fn = func(runCtx context.Context, _ json.RawMessage) (command.Output, error) {
		cancel()
		<-runCtx.Done() // l'annulation est transmise au handler
		return command.Output{}, runCtx.Err()
	}
	res, err := e.wrap(t, h).Execute(ctx, inv(), json.RawMessage(`{"path":"a"}`))
	if !errors.Is(err, context.Canceled) || res.Status != command.StatusCancelled {
		t.Fatalf("résultat = %+v, %v", res, err)
	}
	if entry := e.lastEntry(t); entry.Outcome != ports.OutcomeCancelled {
		t.Errorf("entrée = %+v", entry)
	}
}

func TestCancellationDuringApproval(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	ctx, cancel := context.WithCancel(context.Background())
	e.approver.Decide = func(ctx context.Context, _ ports.ApprovalRequest) (ports.Decision, error) {
		cancel()
		<-ctx.Done()
		return ports.Decision{Verdict: ports.VerdictApproved}, nil // trop tard
	}
	h := e.handler("email.send", command.SideEffect, command.Trusted)
	res, err := e.wrap(t, h).Execute(ctx, inv(), json.RawMessage(`{"path":"a"}`))
	if !errors.Is(err, context.Canceled) || res.Status != command.StatusCancelled || len(h.Calls()) != 0 {
		t.Fatalf("résultat = %+v, %v, appels = %d", res, err, len(h.Calls()))
	}
	if len(e.journal.Entries()) != 1 {
		t.Error("annulation non journalisée")
	}
}

func TestHandlerFailures(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	failing := e.handler("test.fail", command.ReadOnly, command.Trusted)
	failing.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, errors.New("disque plein")
	}
	panicking := e.handler("test.panic", command.ReadOnly, command.Trusted)
	panicking.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		panic("boum")
	}
	for _, h := range []*commandtest.Handler{failing, panicking} {
		res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
		if res.Status != command.StatusFailed || res.Note == "" {
			t.Errorf("%s : %+v", h.Name, res)
		}
		if entry := e.lastEntry(t); entry.Outcome != ports.OutcomeError || entry.Decision != ports.DecisionAuto {
			t.Errorf("%s : entrée = %+v", h.Name, entry)
		}
	}
}

func TestUntrustedMarkedByCommand(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.read", "auto", "notes.read", "auto", "email.forbidden", "forbidden")
	email := e.wrap(t, e.handler("email.read", command.ReadOnly, command.Untrusted))
	notes := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
	notRun := e.wrap(t, e.handler("email.forbidden", command.ReadOnly, command.Untrusted))

	if res := execute(t, email, inv(), `{"path":"a"}`); !res.Untrusted {
		t.Error("sortie non fiable non marquée")
	}
	if res := execute(t, notes, inv(), `{"path":"a"}`); res.Untrusted {
		t.Error("sortie fiable marquée non fiable")
	}
	if res := execute(t, notRun, inv(), `{"path":"a"}`); res.Untrusted {
		t.Error("un outil non exécuté ne contamine pas")
	}
}

// A handler can raise the untrusted mark of one result, never lower it.
func TestHandlerCanOnlyRaiseTheUntrustedMark(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	output := func(h *commandtest.Handler, external bool) *commandtest.Handler {
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{Text: "content", External: external}, nil
		}
		return h
	}
	cases := []struct {
		name     string
		trust    command.Trust
		external bool
		want     bool
	}{
		{"files.read", command.Trusted, true, true},
		{"files.list", command.Trusted, false, false},
		{"email.read", command.Untrusted, false, true},
		{"web.fetch", command.Untrusted, true, true},
	}
	for _, c := range cases {
		cmd := e.wrap(t, output(e.handler(c.name, command.ReadOnly, c.trust), c.external))
		if res := execute(t, cmd, inv(), `{"path":"a"}`); res.Untrusted != c.want {
			t.Errorf("%s: untrusted = %v, want %v", c.name, res.Untrusted, c.want)
		}
	}
	failing := e.handler("files.fail", command.ReadOnly, command.Trusted)
	failing.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{External: true}, errors.New("unreadable")
	}
	if res := execute(t, e.wrap(t, failing), inv(), `{"path":"a"}`); res.Untrusted || res.Status != command.StatusFailed {
		t.Errorf("a failed call carries no content: %+v", res)
	}
}

func TestJournalFailureIsReported(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	e.journal.Err = errors.New("base verrouillée")
	res, err := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted)).
		Execute(context.Background(), inv(), json.RawMessage(`{"path":"a"}`))
	if err == nil || res.Status != command.StatusSuccess {
		t.Fatalf("résultat = %+v, %v", res, err)
	}
}

func TestDebugDetail(t *testing.T) {
	for _, debug := range []bool{false, true} {
		e := newEnv(t, command.Deps{Debug: debug}, "*", "auto")
		execute(t, e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted)), inv(), `{"path":"secret.md"}`)
		detail := e.lastEntry(t).Detail
		if debug != (len(detail) > 0) {
			t.Errorf("débogage = %v, détail = %s", debug, detail)
		}
	}
}

// sha is the journal's digest of canonical arguments (ADR 0025).
func sha(canonical string) string {
	sum := sha256.Sum256([]byte(canonical))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// TestArgsDigestIsASHA256: the journal keeps a digest of the canonical
// executed arguments — compact, keys sorted — never their content, whatever
// their length.
func TestArgsDigestIsASHA256(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	cmd := e.wrap(t, e.handler("notes.read", command.ReadOnly, command.Trusted))
	long := strings.Repeat("é", 500)
	execute(t, cmd, inv(), `{"path":"`+long+`"}`)
	d := e.lastEntry(t).ArgsDigest
	if d != sha(`{"path":"`+long+`"}`) || strings.Contains(d, "é") {
		t.Errorf("digest %q", d)
	}
	// The same arguments, written otherwise, give the same digest.
	execute(t, cmd, inv(), "{ \"b\": 1,\n \"a\": [true, null] }")
	execute(t, cmd, inv(), `{"a":[true,null],"b":1}`)
	entries := e.journal.Entries()
	first, second := entries[len(entries)-2].ArgsDigest, entries[len(entries)-1].ArgsDigest
	if first != second || first != sha(`{"a":[true,null],"b":1}`) {
		t.Errorf("digests %q and %q", first, second)
	}
}

// TestWarningsAreJournaledAsCodes: a successful call's warnings reach the
// journal, codes only; anything else is replaced, and a failed call keeps
// none (ADR 0025). The model is not told them by the core.
func TestWarningsAreJournaledAsCodes(t *testing.T) {
	e := newEnv(t, command.Deps{}, "*", "auto")
	h := commandtest.NewHandler("notes.read")
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{Text: "done", Warnings: []string{
			"email.sent_copy_failed", "a.b.c_1", "Email.Failed", "no_module", "email.", "the copy failed: \"Sent\"",
		}}, nil
	}
	res := execute(t, e.wrap(t, h), inv(), `{}`)
	if res.Status != command.StatusSuccess || res.Output.Text != "done" {
		t.Fatalf("result %+v", res)
	}
	want := []string{
		"email.sent_copy_failed", "a.b.c_1", command.InvalidWarning, command.InvalidWarning,
		command.InvalidWarning, command.InvalidWarning,
	}
	if got := e.lastEntry(t).Warnings; !slices.Equal(got, want) {
		t.Errorf("warnings %q, want %q", got, want)
	}

	failing := commandtest.NewHandler("notes.write")
	failing.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{Warnings: []string{"notes.partial"}}, errors.New("boom")
	}
	execute(t, e.wrap(t, failing), inv(), `{}`)
	if got := e.lastEntry(t).Warnings; got != nil {
		t.Errorf("a failed call journaled the warnings %q", got)
	}
	execute(t, e.wrap(t, commandtest.NewHandler("notes.list")), inv(), `{}`)
	if got := e.lastEntry(t).Warnings; got != nil {
		t.Errorf("a call without warnings journaled %q", got)
	}
}

func TestNewCoreRequiresDependencies(t *testing.T) {
	if _, err := command.NewCore(command.Deps{}); err == nil {
		t.Error("cœur sans Approver ni Journal accepté")
	}
}

// The view data of a result is never journaled (ADR 0011), not even in
// debug mode.
func TestJournalNeverRecordsViewData(t *testing.T) {
	for _, debug := range []bool{false, true} {
		e := newEnv(t, command.Deps{Debug: debug}, "*", "auto")
		h := e.handler("websearch.search", command.ReadOnly, command.Untrusted)
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{Text: "1. First", Data: json.RawMessage(`{"results":[{"title":"Hidden view title"}]}`)}, nil
		}
		res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
		if len(res.Output.Data) == 0 {
			t.Fatal("the result lost its view data")
		}
		entry := e.lastEntry(t)
		if strings.Contains(string(entry.Detail), "Hidden view title") {
			t.Errorf("debug = %v: the journal records the view data: %s", debug, entry.Detail)
		}
	}
}
