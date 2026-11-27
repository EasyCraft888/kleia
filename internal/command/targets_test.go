package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// abs is an absolute path of the platform, from its elements: under / on
// Unix, under C:\ on Windows, where /home/u is not absolute.
func abs(elems ...string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root}, elems...)...)
}

var projects = abs("home", "u", "Projects")

// constrainedEnv is a core whose files.write rule is level inside projects
// and outside out of it, with a files.write handler that tells its path.
func constrainedEnv(t *testing.T, level, outside ports.PermissionLevel) (*env, commandtest.Targeted) {
	t.Helper()
	e := newEnv(t, command.Deps{})
	p, err := policy.New([]ports.PermissionRule{{Pattern: "files.write", Level: level,
		Constraints: &ports.Constraints{Folders: []string{projects}, Outside: outside}}})
	if err != nil {
		t.Fatal(err)
	}
	e.core.SetPolicy(p)
	return e, commandtest.Targeted{Handler: e.handler("files.write", command.SideEffect, command.Trusted)}
}

func pathArgs(path string) string {
	b, _ := json.Marshal(map[string]string{"path": path})
	return string(b)
}

func TestConstraintsInsideRunsAtTheRuleLevel(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	res := execute(t, e.wrap(t, h), inv(), pathArgs(filepath.Join(projects, "a.txt")))
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionAuto || len(e.approver.Requests()) != 0 {
		t.Fatalf("result = %+v, %d requests", res, len(e.approver.Requests()))
	}
}

func TestConstraintsOutsideAsksWithTheReason(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	res := execute(t, e.wrap(t, h), inv(), pathArgs(abs("etc", "hosts")))
	if res.Status != command.StatusSuccess || res.Decision != ports.DecisionApproved {
		t.Fatalf("result = %+v", res)
	}
	reqs := e.approver.Requests()
	if len(reqs) != 1 || reqs[0].Reason != ports.ReasonConstraint ||
		!slices.Equal(reqs[0].Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeSession}) {
		t.Fatalf("requests = %+v", reqs)
	}
}

func TestConstraintsOutsideForbiddenRefuses(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelForbidden)
	res := execute(t, e.wrap(t, h), inv(), pathArgs(abs("etc", "hosts")))
	if res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden || len(h.Calls()) != 0 || len(e.approver.Requests()) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if entry := e.lastEntry(t); entry.Decision != ports.DecisionForbidden || entry.Outcome != ports.OutcomeNotRun {
		t.Errorf("journal = %+v", entry)
	}
}

func TestConstraintsSessionGrantCoversTheConstraint(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeSession}, nil
	}
	cmd := e.wrap(t, h)
	for range 2 {
		if res := execute(t, cmd, inv(), pathArgs(abs("etc", "hosts"))); res.Status != command.StatusSuccess {
			t.Fatalf("result = %+v", res)
		}
	}
	if n := len(e.approver.Requests()); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestConstraintsTargetsAfterPreparation(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelForbidden)
	prep := targetedPreparer{Targeted: h, args: pathArgs(abs("etc", "hosts"))}
	res := execute(t, e.wrap(t, prep), inv(), pathArgs(filepath.Join(projects, "a")))
	if res.Status != command.StatusForbidden {
		t.Fatalf("the prepared path was not checked: %+v", res)
	}
}

type targetedPreparer struct {
	commandtest.Targeted
	args string
}

func (p targetedPreparer) Prepare(context.Context, json.RawMessage) (command.Prepared, error) {
	return command.Prepared{Args: json.RawMessage(p.args)}, nil
}

func TestConstraintsTargetsErrorIsInvalidArgs(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	h.Err = errors.New("bad path")
	res := execute(t, e.wrap(t, h), inv(), pathArgs("x"))
	if res.Status != command.StatusInvalidArgs || len(h.Calls()) != 0 {
		t.Fatalf("result = %+v", res)
	}
}

type panickyTargets struct{ *commandtest.Handler }

func (panickyTargets) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetFolders}
}

func (panickyTargets) Targets(context.Context, json.RawMessage) (ports.Targets, error) {
	panic("boom")
}

func TestConstraintsTargetsPanicFails(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelAuto, ports.LevelConfirm)
	res := execute(t, e.wrap(t, panickyTargets{h.Handler}), inv(), pathArgs("x"))
	if res.Status != command.StatusFailed || len(h.Calls()) != 0 {
		t.Fatalf("result = %+v", res)
	}
}

func TestConstraintsEditedOutsideForbiddenRefuses(t *testing.T) {
	e, h := constrainedEnv(t, ports.LevelConfirm, ports.LevelForbidden)
	edit := func(path string) {
		e.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce, EditedArgs: json.RawMessage(pathArgs(path))}, nil
		}
	}
	cmd := e.wrap(t, h)
	edit(abs("etc", "hosts"))
	res := execute(t, cmd, inv(), pathArgs(filepath.Join(projects, "a")))
	if res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden || len(h.Calls()) != 0 {
		t.Fatalf("edited outside: %+v", res)
	}
	edit(filepath.Join(projects, "b"))
	if res := execute(t, cmd, inv(), pathArgs(filepath.Join(projects, "a"))); res.Status != command.StatusSuccess {
		t.Fatalf("edited inside: %+v", res)
	}
	edit("bad")
	if res := execute(t, e.wrap(t, pickyTargets{h}), inv(), pathArgs(filepath.Join(projects, "a"))); res.Status != command.StatusInvalidArgs {
		t.Fatalf("edited, targets refused: %+v", res)
	}
}

// pickyTargets refuses the path "bad".
type pickyTargets struct{ commandtest.Targeted }

func (p pickyTargets) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	if string(args) == pathArgs("bad") {
		return ports.Targets{}, errors.New("bad path")
	}
	return p.Targeted.Targets(ctx, args)
}

func TestConstraintsWithinTheConversation(t *testing.T) {
	kleia := filepath.Join(projects, "kleia")
	perms := &commandtest.Permissions{}
	perms.Set("conv-1", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{kleia}}})
	e := newEnv(t, command.Deps{Permissions: perms})
	p, err := policy.New([]ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Folders: []string{projects}}}})
	if err != nil {
		t.Fatal(err)
	}
	e.core.SetPolicy(p)
	cmd := e.wrap(t, commandtest.Targeted{Handler: e.handler("files.write", command.SideEffect, command.Trusted)})
	if res := execute(t, cmd, inv(), pathArgs(filepath.Join(kleia, "a"))); res.Decision != ports.DecisionAuto {
		t.Fatalf("inside both: %+v", res)
	}
	if res := execute(t, cmd, inv(), pathArgs(filepath.Join(projects, "other"))); res.Decision != ports.DecisionApproved {
		t.Fatalf("outside the conversation's: %+v", res)
	}
	if reqs := e.approver.Requests(); len(reqs) != 1 || reqs[0].Reason != ports.ReasonConstraint {
		t.Fatalf("requests = %+v", reqs)
	}
}
