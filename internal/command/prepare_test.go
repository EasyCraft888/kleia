package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

// preparing is a spy handler that prepares its arguments (ADR 0014).
type preparing struct {
	*commandtest.Handler
	prepare  func(ctx context.Context, args json.RawMessage) (command.Prepared, error)
	onceOnly bool
}

func (h preparing) Spec() command.Spec {
	s := h.Handler.Spec()
	s.OnceOnly = h.onceOnly
	return s
}

func (h preparing) Prepare(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
	return h.prepare(ctx, args)
}

// preparer builds a side-effect handler whose Prepare logs "prepare" and
// returns what fn returns.
func (e *env) preparer(name string, fn func(json.RawMessage) (command.Prepared, error)) preparing {
	return preparing{
		Handler: e.handler(name, command.SideEffect, command.Trusted),
		prepare: func(ctx context.Context, args json.RawMessage) (command.Prepared, error) {
			e.log.Add("prepare")
			if _, ok := command.InvocationFrom(ctx); !ok {
				return command.Prepared{}, errors.New("no invocation in the context")
			}
			return fn(args)
		},
	}
}

func fill(path string) func(json.RawMessage) (command.Prepared, error) {
	return func(json.RawMessage) (command.Prepared, error) {
		return command.Prepared{Args: json.RawMessage(`{"path":"` + path + `"}`)}, nil
	}
}

func TestPrepareRunsBeforeTheApproval(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "confirm")
	h := e.preparer("files.delete", fill("filled.txt"))

	res := execute(t, e.wrap(t, h), inv(), `{"path":"a.txt"}`)
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionApproved {
		t.Fatalf("result = %+v", res)
	}
	if got, want := e.log.Steps(), []string{"prepare", "approve", "run", "journal"}; !slices.Equal(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	// The prepared arguments are the ones approved, run and journaled.
	if req := e.approver.Requests()[0]; string(req.Args) != `{"path":"filled.txt"}` {
		t.Errorf("approval shows %s", req.Args)
	}
	if calls := h.Calls(); string(calls[0]) != `{"path":"filled.txt"}` {
		t.Errorf("run with %s", calls[0])
	}
	if entry := e.lastEntry(t); entry.ArgsDigest != sha(`{"path":"filled.txt"}`) {
		t.Errorf("journaled %s", entry.ArgsDigest)
	}
}

func TestPrepareOnTheAutoPath(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "auto")
	h := e.preparer("files.delete", fill("filled.txt"))

	res := execute(t, e.wrap(t, h), inv(), `{"path":"a.txt"}`)
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionAuto {
		t.Fatalf("result = %+v", res)
	}
	if got, want := e.log.Steps(), []string{"prepare", "run", "journal"}; !slices.Equal(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	if calls := h.Calls(); string(calls[0]) != `{"path":"filled.txt"}` {
		t.Errorf("run with %s", calls[0])
	}
}

func TestPrepareKeepsTheArgumentsWhenItReturnsNone(t *testing.T) {
	e := newEnv(t, command.Deps{}, "files.delete", "auto")
	h := e.preparer("files.delete", func(json.RawMessage) (command.Prepared, error) { return command.Prepared{}, nil })

	execute(t, e.wrap(t, h), inv(), `{"path":"a.txt"}`)
	if calls := h.Calls(); len(calls) != 1 || string(calls[0]) != `{"path":"a.txt"}` {
		t.Errorf("run with %s", calls)
	}
}

func TestPrepareIsNotCalled(t *testing.T) {
	cases := []struct {
		name, level, args string
		status            command.Status
	}{
		{"forbidden", "forbidden", `{"path":"a"}`, command.StatusForbidden},
		{"invalid arguments", "confirm", `{"path":3}`, command.StatusInvalidArgs},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, command.Deps{}, "files.delete", c.level)
			res := execute(t, e.wrap(t, e.preparer("files.delete", fill("x"))), inv(), c.args)
			if res.Status != c.status {
				t.Fatalf("status = %s", res.Status)
			}
			if got := e.log.Steps(); !slices.Equal(got, []string{"journal"}) {
				t.Errorf("steps = %v", got)
			}
		})
	}
}

func TestPrepareFailures(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(json.RawMessage) (command.Prepared, error)
		status  command.Status
		outcome ports.Outcome
		note    string
	}{
		{"invalid arguments", func(json.RawMessage) (command.Prepared, error) {
			return command.Prepared{}, fmt.Errorf("name the account: %w", command.ErrInvalidArgs)
		}, command.StatusInvalidArgs, ports.OutcomeNotRun, "name the account"},
		{"other error", func(json.RawMessage) (command.Prepared, error) {
			return command.Prepared{}, errors.New("no account configured")
		}, command.StatusFailed, ports.OutcomeError, "no account configured"},
		{"prepared arguments the schema refuses", func(json.RawMessage) (command.Prepared, error) {
			return command.Prepared{Args: json.RawMessage(`{"path":""}`)}, nil
		}, command.StatusFailed, ports.OutcomeError, "prepared arguments"},
		{"panic", func(json.RawMessage) (command.Prepared, error) {
			panic("boom")
		}, command.StatusFailed, ports.OutcomeError, "boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, command.Deps{}, "files.delete", "confirm")
			h := e.preparer("files.delete", c.prepare)
			res := execute(t, e.wrap(t, h), inv(), `{"path":"a"}`)
			if res.Status != c.status || res.Decision != ports.DecisionNone || !strings.Contains(res.Note, c.note) {
				t.Fatalf("result = %+v", res)
			}
			if got := e.log.Steps(); !slices.Equal(got, []string{"prepare", "journal"}) {
				t.Errorf("steps = %v: nothing after a failed preparation", got)
			}
			if entry := e.lastEntry(t); entry.Decision != ports.DecisionNone || entry.Outcome != c.outcome {
				t.Errorf("entry = %+v", entry)
			}
		})
	}
}

func TestOnceOnlyToolIsNeverGrantedForTheSession(t *testing.T) {
	e := newEnv(t, command.Deps{}, "email.send", "confirm")
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}, nil
	}
	h := e.preparer("email.send", func(json.RawMessage) (command.Prepared, error) { return command.Prepared{}, nil })
	h.onceOnly = true
	cmd := e.wrap(t, h)

	execute(t, cmd, inv(), `{"path":"a"}`)
	execute(t, cmd, inv(), `{"path":"b"}`)
	reqs := e.approver.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d approvals asked, want 2: a session grant covered a once-only tool", len(reqs))
	}
	for _, r := range reqs {
		if !slices.Equal(r.Scopes, []ports.Scope{ports.ScopeOnce}) {
			t.Errorf("scopes offered = %v, want once only", r.Scopes)
		}
	}
}
