package command_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

// Edited arguments (ADR 0016): the fixed ones cannot change, an edit is
// reported to the model, an identical answer is not an edit.

const draftSchema = `{
	"type": "object",
	"properties": {"account": {"type": "string"}, "to": {"type": "string"}, "body": {"type": "string"}},
	"required": ["to"],
	"additionalProperties": false
}`

const editedNotice = "\n\nNote: the user edited the arguments before approving; the tool ran with: "

// fixing is a spy handler whose spec fixes some arguments.
type fixing struct {
	*commandtest.Handler
	fixed []string
}

func (h fixing) Spec() command.Spec {
	s := h.Handler.Spec()
	s.Fixed = h.fixed
	return s
}

func (e *env) draft(t *testing.T, edited string) (*commandtest.Handler, *command.Command) {
	t.Helper()
	h := e.handler("email.send", command.SideEffect, command.Trusted)
	h.Schema = draftSchema
	cmd := e.wrap(t, fixing{Handler: h, fixed: []string{"account"}})
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: json.RawMessage(edited)}, nil
	}
	return h, cmd
}

func TestFixedArgumentsCannotBeEdited(t *testing.T) {
	cases := []struct{ name, proposed, edited string }{
		{"changed", `{"account":"work","to":"bob"}`, `{"account":"home","to":"bob"}`},
		{"removed", `{"account":"work","to":"bob"}`, `{"to":"bob"}`},
		{"added", `{"to":"bob"}`, `{"account":"home","to":"bob"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, command.Deps{}, "email.send", "confirm")
			h, cmd := e.draft(t, c.edited)
			res := execute(t, cmd, inv(), c.proposed)
			if res.Status != command.StatusInvalidArgs || !strings.Contains(res.Note, "account cannot be changed") {
				t.Fatalf("result = %+v", res)
			}
			if len(h.Calls()) != 0 || len(res.Edited) != 0 {
				t.Errorf("ran %d times, edited %s", len(h.Calls()), res.Edited)
			}
			if entry := e.lastEntry(t); entry.Decision != ports.DecisionApproved || entry.Outcome != ports.OutcomeNotRun {
				t.Errorf("entry = %+v", entry)
			}
		})
	}
}

func TestFixedArgumentAbsentOnBothSidesIsUnchanged(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	h, cmd := e.draft(t, `{"to":"carol"}`)
	if res := execute(t, cmd, inv(), `{"to":"bob"}`); res.Status != command.StatusSuccess {
		t.Fatalf("result = %+v", res)
	}
	if calls := h.Calls(); len(calls) != 1 || string(calls[0]) != `{"to":"carol"}` {
		t.Errorf("run with %s", calls)
	}
}

func TestEditedArgumentsAreReportedToTheModel(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	h, cmd := e.draft(t, `{"account":"work",  "to":"carol", "body":"Saturday"}`)
	h.Text = "sent"
	res := execute(t, cmd, inv(), `{"account":"work","to":"bob","body":"Friday"}`)
	if res.Status != command.StatusSuccess {
		t.Fatalf("result = %+v", res)
	}
	want := "sent" + editedNotice + `{"account":"work","body":"Saturday","to":"carol"}`
	if got := res.Text(); got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestIdenticalOrNoEditIsNotReported(t *testing.T) {
	cases := []struct{ name, edited string }{
		{"identical, re-encoded", "{\n  \"to\": \"bob\",\n  \"account\": \"work\"\n}"},
		{"not edited", ``},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, command.Deps{}, "email.send", "confirm")
			h, cmd := e.draft(t, c.edited)
			h.Text = "sent"
			res := execute(t, cmd, inv(), `{"account":"work","to":"bob"}`)
			if res.Status != command.StatusSuccess || len(res.Edited) != 0 || res.Text() != "sent" {
				t.Errorf("result = %+v, text %q", res, res.Text())
			}
		})
	}
}

func TestEditedNoticeFollowsAFailure(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	h, cmd := e.draft(t, `{"to":"carol"}`)
	h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
		return command.Output{}, command.ErrInvalidArgs
	}
	res := execute(t, cmd, inv(), `{"to":"bob"}`)
	if res.Status != command.StatusInvalidArgs || !strings.HasSuffix(res.Text(), editedNotice+`{"to":"carol"}`) {
		t.Errorf("result = %+v, text %q", res, res.Text())
	}
}

func TestPreparedDetailsReachTheApproval(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "confirm")
	h := e.preparer("files.delete", func(json.RawMessage) (command.Prepared, error) {
		return command.Prepared{Details: map[string]string{"from": "alice@work.test"}}, nil
	})
	execute(t, e.wrap(t, h), inv(), `{"path":"a.txt"}`)
	reqs := e.approver.Requests()
	if len(reqs) != 1 || reqs[0].Details["from"] != "alice@work.test" {
		t.Fatalf("requests = %+v", reqs)
	}
	if entry := e.lastEntry(t); strings.Contains(entry.ArgsDigest, "alice") {
		t.Errorf("details journaled: %+v", entry)
	}
}

// preparedFixing is a spy handler that prepares its arguments and fixes some.
type preparedFixing struct {
	preparing
	fixed []string
}

func (h preparedFixing) Spec() command.Spec {
	s := h.preparing.Spec()
	s.Fixed = h.fixed
	return s
}

// The note echoes what the user edited: the fixed arguments the preparation
// filled in (a reply's account and threading, from the server) are left
// out; a fixed argument the model's call held stays (ADR 0019).
func TestEditedNoteLeavesOutPreparedFixedArguments(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	p := e.preparer("email.send", func(json.RawMessage) (command.Prepared, error) {
		return command.Prepared{Args: json.RawMessage(`{"account":"work","inReplyTo":"m1","thread":"<id@server.test>","to":"bob"}`)}, nil
	})
	p.Schema = `{"type": "object", "properties": {"account": {"type": "string"}, "inReplyTo": {"type": "string"},
		"thread": {"type": "string"}, "to": {"type": "string"}}, "additionalProperties": false}`
	p.Text = "sent"
	cmd := e.wrap(t, preparedFixing{preparing: p, fixed: []string{"account", "inReplyTo", "thread"}})
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, EditedArgs: json.RawMessage(
			`{"account":"work","inReplyTo":"m1","thread":"<id@server.test>","to":"carol"}`)}, nil
	}
	res := execute(t, cmd, inv(), `{"inReplyTo":"m1","to":"bob"}`)
	if res.Status != command.StatusSuccess {
		t.Fatalf("result = %+v", res)
	}
	if calls := p.Calls(); len(calls) != 1 || !strings.Contains(string(calls[0]), "server.test") {
		t.Errorf("run with %s", calls)
	}
	want := "sent" + editedNotice + `{"inReplyTo":"m1","to":"carol"}`
	if got := res.Text(); got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}
