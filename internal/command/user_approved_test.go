package command_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// userChain is the chain of a call the user made in Kleia's own window.
var userChain = []ports.Caller{{Kind: ports.CallerUser, ID: "user"}}

// approvedBeforehand is a call the user approved in Kleia's own window
// before it was made (ADR 0092), in the conversation conversation.
func approvedBeforehand(conversation ports.ConversationID) command.Invocation {
	return command.Invocation{Conversation: conversation, Chain: userChain, UserApproved: true}
}

// At a "confirm" level, a call the user approved beforehand runs without
// the approver, journaled as approved, with the user's chain and no grant.
func TestACallTheUserApprovedRunsWithoutAsking(t *testing.T) {
	environment := newEnv(t, command.Deps{}, "files.create", "confirm")
	create := environment.wrap(t, environment.handler("files.create", command.SideEffect, command.Trusted))

	result := execute(t, create, approvedBeforehand("conv-1"), `{"path":"a.md"}`)
	if result.Status != command.StatusSuccess || result.Decision != ports.DecisionApproved {
		t.Fatalf("result = %+v", result)
	}
	if requests := environment.approver.Requests(); len(requests) != 0 {
		t.Fatalf("the approver was asked %d time(s)", len(requests))
	}
	if got, want := environment.log.Steps(), []string{"run", "journal"}; !slices.Equal(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	entry := environment.lastEntry(t)
	if entry.Tool != "files.create" || entry.Decision != ports.DecisionApproved || entry.Outcome != ports.OutcomeSuccess ||
		!slices.Equal(entry.Chain, userChain) || entry.Grant != nil {
		t.Errorf("journal entry = %+v", entry)
	}
}

// The flag answers the "confirm" step only: an automatic call stays
// automatic.
func TestACallTheUserApprovedAtAnAutomaticLevelIsAutomatic(t *testing.T) {
	environment := newEnv(t, command.Deps{}, "files.create", "auto")
	create := environment.wrap(t, environment.handler("files.create", command.SideEffect, command.Trusted))

	if result := execute(t, create, approvedBeforehand("conv-1"), `{"path":"a.md"}`); result.Decision != ports.DecisionAuto {
		t.Fatalf("result = %+v", result)
	}
}

// The user's "forbidden" still refuses a call the user approved, before
// anything runs.
func TestACallTheUserApprovedIsRefusedWhenForbidden(t *testing.T) {
	environment := newEnv(t, command.Deps{}, "files.create", "forbidden")
	create := environment.wrap(t, environment.handler("files.create", command.SideEffect, command.Trusted))

	result := execute(t, create, approvedBeforehand("conv-1"), `{"path":"a.md"}`)
	if result.Status != command.StatusForbidden || result.Decision != ports.DecisionForbidden {
		t.Fatalf("result = %+v", result)
	}
	if got := environment.log.Steps(); !slices.Equal(got, []string{"journal"}) {
		t.Errorf("steps = %v", got)
	}
	if entry := environment.lastEntry(t); entry.Decision != ports.DecisionForbidden || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("journal entry = %+v", entry)
	}
	if requests := environment.approver.Requests(); len(requests) != 0 {
		t.Fatalf("the approver was asked %d time(s)", len(requests))
	}
}

// A call outside the folders of a rule whose outside is forbidden is still
// refused: the constraints apply to a call the user approved.
func TestACallTheUserApprovedOutsideForbiddenConstraintsIsRefused(t *testing.T) {
	environment, handler := constrainedEnv(t, ports.LevelConfirm, ports.LevelForbidden)
	write := environment.wrap(t, handler)

	result := execute(t, write, approvedBeforehand("conv-1"), pathArgs(abs("tmp", "a.md")))
	if result.Status != command.StatusForbidden || len(environment.approver.Requests()) != 0 {
		t.Fatalf("result = %+v, %d request(s)", result, len(environment.approver.Requests()))
	}
}

// A call outside the folders of a rule whose outside is "confirm" runs
// without the approver: the user's approval beforehand answers the
// constraint's question too, and the call is journaled as approved.
func TestACallTheUserApprovedOutsideConfirmConstraintsRuns(t *testing.T) {
	environment, handler := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	write := environment.wrap(t, handler)

	result := execute(t, write, approvedBeforehand("conv-1"), pathArgs(abs("tmp", "a.md")))
	if result.Status != command.StatusSuccess || result.Decision != ports.DecisionApproved {
		t.Fatalf("result = %+v", result)
	}
	if requests := environment.approver.Requests(); len(requests) != 0 {
		t.Fatalf("the approver was asked %d time(s)", len(requests))
	}
	entry := environment.lastEntry(t)
	if entry.Decision != ports.DecisionApproved || entry.Outcome != ports.OutcomeSuccess ||
		!slices.Equal(entry.Chain, userChain) || entry.Grant != nil {
		t.Errorf("journal entry = %+v", entry)
	}
}

// Invalid arguments are refused before any other step, approved or not.
func TestACallTheUserApprovedWithInvalidArgumentsIsRejected(t *testing.T) {
	environment := newEnv(t, command.Deps{}, "files.create", "confirm")
	create := environment.wrap(t, environment.handler("files.create", command.SideEffect, command.Trusted))

	result := execute(t, create, approvedBeforehand("conv-1"), `{"path":3}`)
	if result.Status != command.StatusInvalidArgs {
		t.Fatalf("result = %+v", result)
	}
	if got := environment.log.Steps(); !slices.Equal(got, []string{"journal"}) {
		t.Errorf("steps = %v: the tool ran", got)
	}
}

// A "once" grant waiting in the conversation is neither used nor consumed
// by a call the user approved: the model's next call runs on it.
func TestACallTheUserApprovedLeavesAOnceGrant(t *testing.T) {
	requests := newRequestEnv(t, true, "files.write", "confirm")
	write := requests.targeted(t, "files.write")
	requests.approver.Decide = answering(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce})
	folder := abs("home", "me", "Projects")
	requests.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r","constraints":{"folders":[`+quote(folder)+`]}}`)
	asked := len(requests.approver.Requests())

	result := execute(t, write, approvedBeforehand("c"), pathArgs(filepath.Join(folder, "a.md")))
	if result.Status != command.StatusSuccess || result.Decision != ports.DecisionApproved {
		t.Fatalf("approved beforehand: %+v", result)
	}
	if entry := requests.lastEntry(t); entry.Grant != nil {
		t.Fatalf("the call ran on the grant %+v", entry.Grant)
	}
	if got := len(requests.approver.Requests()); got != asked {
		t.Fatalf("the approver was asked %d more time(s)", got-asked)
	}

	if result := execute(t, write, invIn("c"), pathArgs(filepath.Join(folder, "b.md"))); result.Decision != ports.DecisionGranted {
		t.Fatalf("the model's call after it: %+v", result)
	}
}

// An escalated call the user approved beforehand still asks the approver:
// the gesture did not show the escalation's reasons (ADR 0088, ADR 0092).
func TestAnEscalatedCallTheUserApprovedStillAsks(t *testing.T) {
	requests := newRequestEnv(t, true, "page.write", "confirm")
	write, tool := requests.escalatingTool(t, escalating{})

	result := execute(t, write, approvedBeforehand("c"), scripted)
	if result.Status != command.StatusSuccess || len(tool.Calls()) != 1 {
		t.Fatalf("result = %+v", result)
	}
	asked := requests.approver.Requests()
	if len(asked) != 1 || !slices.Equal(asked[0].Escalations, escalatedReasons) {
		t.Fatalf("approver requests = %+v", asked)
	}
	if entry := requests.lastEntry(t); !slices.Equal(entry.Escalations, escalatedReasons) {
		t.Errorf("journal entry = %+v", entry)
	}
}
