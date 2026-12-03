package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ground is what a rechecked call rests on: the user changes it while the
// confirmation waits.
type ground struct {
	state   string
	reasons []string
	fail    error
	panics  bool
}

// rechecked is a tool whose escalation reads its ground: the reasons, and a
// state made of the ground's and the arguments.
type rechecked struct {
	*commandtest.Handler
	ground *ground
}

func (tool rechecked) Escalate(_ context.Context, args json.RawMessage) (command.Escalation, error) {
	if tool.ground.panics {
		panic("boom")
	}
	if tool.ground.fail != nil {
		return command.Escalation{}, tool.ground.fail
	}
	return command.Escalation{Reasons: tool.ground.reasons, State: tool.ground.state + " " + string(args), Details: map[string]string{"read": "once"}}, nil
}

// recheckedTool registers page.write, confirmed by the user's rule, and
// approves its calls after while (the user acting while the dialog waits),
// with edited arguments when set.
func recheckedTool(t *testing.T, start ground, while func(*ground), edited string) (*requestEnv, *command.Command, rechecked) {
	t.Helper()
	request := newRequestEnv(t, true, "page.write", "confirm")
	tool := rechecked{Handler: request.handler("page.write", command.SideEffect, command.Trusted), ground: &start}
	cmd := request.wrap(t, tool)
	decision := ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}
	if edited != "" {
		decision.EditedArgs = json.RawMessage(edited)
	}
	request.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		if while != nil {
			while(tool.ground)
		}
		return decision, nil
	}
	return request, cmd, tool
}

// Checked again just before it runs, a call whose ground is unchanged runs,
// whatever the order of its reasons or its details.
func TestRecheckUnchangedRuns(t *testing.T) {
	cases := []struct {
		name  string
		while func(*ground)
	}{
		{"untouched", nil},
		{"the reasons in another order", func(ground *ground) { ground.reasons = []string{"page.contaminated", "page.has_script"} }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request, cmd, tool := recheckedTool(t, ground{state: "v1", reasons: escalatedReasons}, test.while, "")
			res := execute(t, cmd, invIn("c"), plain)
			if res.Status != command.StatusSuccess || len(tool.Calls()) != 1 || res.Error != nil {
				t.Fatalf("result %+v", res)
			}
			if entry := request.lastEntry(t); entry.Error != "" || entry.EscalationState != "v1 "+plain {
				t.Errorf("journal %+v", entry)
			}
		})
	}
}

// What the call rested on changed while the confirmation waited: nothing
// runs, the call fails with its code, no second dialog is asked, and the
// journal keeps the code and the state the call was decided on.
func TestRecheckChangedFails(t *testing.T) {
	cases := []struct {
		name  string
		start ground
		while func(*ground)
	}{
		{"the state differs", ground{state: "v1"}, func(ground *ground) { ground.state = "v2" }},
		{"a reason appears", ground{state: "v1"}, func(ground *ground) { ground.reasons = escalatedReasons }},
		{"a reason goes", ground{state: "v1", reasons: escalatedReasons}, func(ground *ground) { ground.reasons = escalatedReasons[:1] }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			request, cmd, tool := recheckedTool(t, test.start, test.while, "")
			res := execute(t, cmd, invIn("c"), plain)
			if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.CommandChangedWhileWaiting ||
				len(tool.Calls()) != 0 || !strings.Contains(res.Note, "call again") {
				t.Fatalf("result %+v", res)
			}
			if n := len(request.approver.Requests()); n != 1 {
				t.Fatalf("%d requests", n)
			}
			entry := request.lastEntry(t)
			if entry.Outcome != ports.OutcomeError || entry.Error != string(errcode.CommandChangedWhileWaiting) || entry.EscalationState != "v1 "+plain {
				t.Errorf("journal %+v", entry)
			}
		})
	}
}

// After an edit, the decided escalation is the one read for the edited
// arguments: the re-check compares against it.
func TestRecheckComparesTheEditedEscalation(t *testing.T) {
	t.Run("unchanged since the edit", func(t *testing.T) {
		request, cmd, tool := recheckedTool(t, ground{state: "v1"}, nil, scripted)
		res := execute(t, cmd, invIn("c"), plain)
		if res.Status != command.StatusSuccess || len(tool.Calls()) != 1 || string(tool.Calls()[0]) != scripted {
			t.Fatalf("result %+v", res)
		}
		if entry := request.lastEntry(t); entry.EscalationState != "v1 "+scripted {
			t.Errorf("journal %+v", entry)
		}
	})
	// The edited arguments are read after the dialog: what changed while it
	// waited is what the edited call is decided on.
	t.Run("changed while waiting, then read for the edit", func(t *testing.T) {
		request, cmd, tool := recheckedTool(t, ground{state: "v1"}, func(ground *ground) { ground.state = "v2" }, scripted)
		res := execute(t, cmd, invIn("c"), plain)
		if res.Status != command.StatusSuccess || len(tool.Calls()) != 1 {
			t.Fatalf("result %+v", res)
		}
		if entry := request.lastEntry(t); entry.EscalationState != "v2 "+scripted {
			t.Errorf("journal %+v", entry)
		}
	})
}

// An error or a panic of the re-check stops the call as on the first read.
func TestRecheckFailures(t *testing.T) {
	coded := errcode.New(errcode.FilesNotFound, "path", "a")
	cases := []struct {
		name   string
		while  func(*ground)
		status command.Status
	}{
		{"an error refuses the arguments", func(ground *ground) { ground.fail = coded }, command.StatusInvalidArgs},
		{"an uncoded error refuses them too", func(ground *ground) { ground.fail = errors.New("unreadable") }, command.StatusInvalidArgs},
		{"a panic fails the call", func(ground *ground) { ground.panics = true }, command.StatusFailed},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, cmd, tool := recheckedTool(t, ground{state: "v1"}, test.while, "")
			res := execute(t, cmd, invIn("c"), plain)
			if res.Status != test.status || len(tool.Calls()) != 0 || !strings.HasPrefix(res.Note, "checked again before running") {
				t.Fatalf("result %+v", res)
			}
		})
	}
	t.Run("the code of an error is kept", func(t *testing.T) {
		request, cmd, _ := recheckedTool(t, ground{state: "v1"}, func(ground *ground) { ground.fail = coded }, "")
		res := execute(t, cmd, invIn("c"), plain)
		if res.Error == nil || res.Error.Code != errcode.FilesNotFound {
			t.Fatalf("result %+v", res)
		}
		if entry := request.lastEntry(t); entry.Error != string(errcode.FilesNotFound) {
			t.Errorf("journal %+v", entry)
		}
	})
}
