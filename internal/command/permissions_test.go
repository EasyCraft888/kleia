package command_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// quote is s as a JSON string: a Windows path's backslashes escaped.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// requestEnv is a core with permissions.request over its registered
// tools, the conversations' rules in perms and the grants saved into them.
type requestEnv struct {
	*env
	perms   *commandtest.Permissions
	grants  *commandtest.Grants
	tools   map[string]*command.Command
	request *command.Command
}

func newRequestEnv(t *testing.T, withGrants bool, rules ...string) *requestEnv {
	t.Helper()
	return newRequestEnvWith(t, command.Deps{}, withGrants, rules...)
}

// newRequestEnvWith is newRequestEnv over deps (Incognito, Debug...).
func newRequestEnvWith(t *testing.T, deps command.Deps, withGrants bool, rules ...string) *requestEnv {
	t.Helper()
	perms := &commandtest.Permissions{}
	r := &requestEnv{perms: perms, tools: map[string]*command.Command{}}
	deps.Permissions = perms
	if withGrants {
		r.grants = &commandtest.Grants{Perms: perms, Defaults: commandtest.Rules(rules...)}
		deps.Grants = r.grants
	}
	r.env = newEnv(t, deps, append([]string{command.PermissionRequestName, "auto"}, rules...)...)
	r.request = r.wrap(t, r.core.PermissionRequest(func(name string) (*command.Command, bool) {
		cmd, ok := r.tools[name]
		return cmd, ok
	}))
	return r
}

func (r *requestEnv) tool(t *testing.T, name string, onceOnly bool) *command.Command {
	t.Helper()
	h := r.handler(name, command.SideEffect, command.Trusted)
	h.OnceOnly = onceOnly
	cmd := r.wrap(t, h)
	r.tools[name] = cmd
	return cmd
}

// targeted is a tool whose calls touch the folder of their path.
func (r *requestEnv) targeted(t *testing.T, name string) *command.Command {
	t.Helper()
	h := r.handler(name, command.SideEffect, command.Trusted)
	cmd := r.wrap(t, commandtest.Targeted{Handler: h})
	r.tools[name] = cmd
	return cmd
}

func (r *requestEnv) ask(t *testing.T, inv command.Invocation, args string) (command.Result, command.RequestAnswer) {
	t.Helper()
	res, err := r.request.Execute(context.Background(), inv, json.RawMessage(args))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var a command.RequestAnswer
	if res.Status == command.StatusSuccess {
		if err := json.Unmarshal(res.Output.Data, &a); err != nil {
			t.Fatalf("structured result %s: %v", res.Output.Data, err)
		}
	}
	return res, a
}

// convRules are a conversation's rules; permissions.request stays
// automatic there, as the built-in defaults make it in Kleia.
func convRules(pairs ...string) []ports.PermissionRule {
	return commandtest.Rules(append([]string{command.PermissionRequestName, "auto"}, pairs...)...)
}

func decide(d ports.Decision, err error) func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
	return func(context.Context, ports.ApprovalRequest) (ports.Decision, error) { return d, err }
}

func TestPermissionRequestSpec(t *testing.T) {
	r := newRequestEnv(t, false)
	spec, effects := r.request.Spec(), r.request.Effects()
	if spec.Name != command.PermissionRequestName || spec.Timeout != command.PermissionRequestTimeout || effects.Impact != command.ReadOnly || effects.Output != command.Trusted {
		t.Fatalf("spec %+v, effects %+v", spec, effects)
	}
}

func TestPermissionRequestGrantedForTheConversation(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	write := r.targeted(t, "files.write")
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation}, nil)

	res, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"save the report","constraints":{"folders":[`+quote(abs("home", "me", "Projects"))+`]}}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeConversation || !strings.HasPrefix(res.Text(), "granted (conversation)") {
		t.Fatalf("answer %+v, text %q", a, res.Text())
	}
	req := r.approver.Requests()[0]
	if req.Tool != command.PermissionRequestName || req.View != ports.ViewPermission || req.Permission == nil ||
		req.Permission.Tool != "files.write" || req.Permission.Reason != "save the report" || req.Permission.AboveCeiling ||
		!slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation}) {
		t.Fatalf("request %+v", req)
	}
	rules, _, _ := r.perms.Rules(context.Background(), "c")
	i := slices.IndexFunc(rules, func(p ports.PermissionRule) bool { return p.Pattern == "files.write" })
	if i < 0 || rules[i].Level != ports.LevelAuto || rules[i].Constraints == nil ||
		!slices.Equal(rules[i].Constraints.Folders, []string{abs("home", "me", "Projects")}) || rules[i].Constraints.Outside != ports.LevelConfirm {
		t.Fatalf("rules %+v", rules)
	}
	if res := execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Projects", "a"))); res.Status != command.StatusSuccess || res.Decision != ports.DecisionAuto {
		t.Fatalf("call inside after the grant: %+v", res)
	}
	if res := execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Other", "a"))); res.Decision != ports.DecisionApproved || len(r.approver.Requests()) != 2 {
		t.Fatalf("call outside after the grant: %+v, %d approvals", res, len(r.approver.Requests()))
	}
}

// The "project" scope went with projects (ADR 0086): it is never offered,
// and an answer that still names it is a scope that was not offered. The
// request is granted once and nothing is saved.
func TestPermissionRequestTreatsTheRetiredProjectScopeAsNotOffered(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.Scope("project")}, nil)
	_, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeOnce {
		t.Fatalf("answer %+v", a)
	}
	if req := r.approver.Requests()[0]; !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation}) {
		t.Fatalf("offered %v", req.Scopes)
	}
	rules, _, _ := r.perms.Rules(context.Background(), "c")
	if !reflect.DeepEqual(rules, convRules("files.*", "auto", "files.write", "confirm")) {
		t.Fatalf("the conversation's rules changed: %+v", rules)
	}
}

// A one-shot grant bounded by a folder covers the next call inside it
// only: a call outside neither uses nor spends it.
func TestPermissionRequestOnceGrantFollowsItsConstraints(t *testing.T) {
	r := newRequestEnv(t, false, "files.write", "confirm")
	write := r.targeted(t, "files.write")
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r","constraints":{"folders":[`+quote(abs("home", "me", "Projects"))+`]}}`)
	execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Other", "a")))
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals: the call outside used the grant", n)
	}
	if res := execute(t, write, invIn("c"), pathArgs(abs("home", "me", "Projects", "a"))); res.Decision != ports.DecisionGranted || len(r.approver.Requests()) != 2 {
		t.Fatalf("call inside: %+v, %d approvals", res, len(r.approver.Requests()))
	}
}

// The asked folders are saved as the settings save them: "~" expanded,
// cleaned; a kind the tool does not declare is refused.
func TestPermissionRequestNormalizesItsConstraints(t *testing.T) {
	r := newRequestEnv(t, false, "files.write", "confirm", "files.plain", "confirm")
	r.targeted(t, "files.write")
	r.tool(t, "files.plain", false)
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r","constraints":{"folders":["~/Projects/"]}}`)
	home, _ := os.UserHomeDir()
	if got := r.approver.Requests()[0].Permission.Constraints; got == nil || got.Folders[0] != filepath.Join(home, "Projects") || got.Outside != ports.LevelConfirm {
		t.Fatalf("constraints %+v", got)
	}
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.plain","level":"auto","reason":"r","constraints":{"folders":[`+quote(abs("p"))+`]}}`); res.Status != command.StatusInvalidArgs {
		t.Errorf("undeclared kind: %+v", res)
	}
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r","constraints":{"recipients":["not an address"]}}`); res.Status != command.StatusInvalidArgs {
		t.Errorf("invalid recipient: %+v", res)
	}
	// Outside a conversation, nothing can be granted.
	if _, a := r.ask(t, command.Invocation{Chain: agentChain}, `{"tool":"files.write","level":"auto","reason":"r"}`); a.Status != command.RequestRefused {
		t.Errorf("no conversation: %+v", a)
	}
}

func TestPermissionRequestGrantedOnceCoversTheNextCallOnly(t *testing.T) {
	r := newRequestEnv(t, false, "files.write", "confirm")
	write := r.tool(t, "files.write", false)
	_, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"one file"}`)
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeOnce {
		t.Fatalf("answer %+v", a)
	}
	if req := r.approver.Requests()[0]; !req.Permission.AboveCeiling || !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("request %+v", req)
	}
	// Another conversation does not get it.
	execute(t, write, invIn("other"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 2 {
		t.Fatalf("%d approvals: the other conversation used the grant", n)
	}
	if res := execute(t, write, invIn("c"), `{"path":"a"}`); res.Decision != ports.DecisionGranted || len(r.approver.Requests()) != 2 {
		t.Fatalf("next call: %+v, %d approvals", res, len(r.approver.Requests()))
	}
	execute(t, write, invIn("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 3 {
		t.Fatalf("%d approvals: the grant covered a second call", n)
	}
}

// A one-shot grant given while the conversation was sound does not cross
// its contamination, and a change of the user's rules forgets it.
func TestPermissionRequestOnceGrantIsForgotten(t *testing.T) {
	r := newRequestEnv(t, false, "files.write", "confirm")
	write := r.tool(t, "files.write", false)
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"one file"}`)
	tainted := invIn("c")
	tainted.Contaminated = true
	execute(t, write, tainted, `{"path":"a"}`)
	execute(t, write, invIn("c"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 3 {
		t.Fatalf("%d approvals: the grant crossed the contamination", n)
	}

	r.ask(t, invIn("d"), `{"tool":"files.write","level":"auto","reason":"one file"}`)
	r.core.ForgetConversation("d")
	r.ask(t, invIn("e"), `{"tool":"files.write","level":"auto","reason":"one file"}`)
	changed, err := policy.New([]ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelConfirm}, {Pattern: "notes.*", Level: ports.LevelAuto}})
	if err != nil {
		t.Fatal(err)
	}
	r.core.SetPolicy(changed)
	execute(t, write, invIn("d"), `{"path":"a"}`)
	execute(t, write, invIn("e"), `{"path":"a"}`)
	if n := len(r.approver.Requests()); n != 7 {
		t.Fatalf("%d approvals: a forgotten grant applied", n)
	}
}

func TestPermissionRequestAnsweredWithoutADialog(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto", "email.send", "forbidden", "mail.send", "confirm")
	r.tool(t, "files.write", false)
	r.tool(t, "email.send", false)
	r.tool(t, "mail.send", true)
	r.tools["broken.tool"] = &command.Command{}
	for _, c := range []struct {
		args string
		want command.RequestStatus
	}{
		{`{"tool":"nothing.here","level":"auto","reason":"r"}`, command.RequestUnknownTool},
		{`{"tool":"broken.tool","level":"auto","reason":"r"}`, command.RequestUnknownTool},
		{`{"tool":"email.send","level":"confirm","reason":"r"}`, command.RequestForbidden},
		{`{"tool":"mail.send","level":"auto","reason":"r"}`, command.RequestOnceOnly},
		{`{"tool":"files.write","level":"auto","reason":"r"}`, command.RequestAlreadyAllowed},
		{`{"tool":"files.write","level":"confirm","reason":"r"}`, command.RequestAlreadyAllowed},
	} {
		if _, a := r.ask(t, invIn("c"), c.args); a.Status != c.want {
			t.Errorf("%s: %+v, expected %s", c.args, a, c.want)
		}
	}
	if n := len(r.approver.Requests()); n != 0 {
		t.Errorf("%d approvals", n)
	}
}

// A tool the conversation forbids, not the user: a one-shot grant would
// not help (the refusal comes first); only a rule of the conversation does.
func TestPermissionRequestForAToolTheConversationForbids(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "forbidden")...)
	r.tool(t, "files.write", false)
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeOnce}, nil)
	_, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"confirm","reason":"r"}`)
	if req := r.approver.Requests()[0]; !slices.Equal(req.Scopes, []ports.Scope{ports.ScopeConversation}) {
		t.Fatalf("scopes %v", req.Scopes)
	}
	// "once" was not offered: a scope is never upgraded, the answer is a refusal.
	if a.Status != command.RequestRefused {
		t.Fatalf("answer %+v", a)
	}
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation}, nil)
	if _, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"confirm","reason":"r"}`); a.Status != command.RequestGranted || a.Scope != ports.ScopeConversation {
		t.Fatalf("answer %+v", a)
	}

	// Without grants, nothing can be offered: the request is refused.
	n := newRequestEnv(t, false, "files.*", "auto")
	n.perms.Set("c", convRules("files.*", "auto", "files.write", "forbidden")...)
	n.tool(t, "files.write", false)
	if _, a := n.ask(t, invIn("c"), `{"tool":"files.write","level":"confirm","reason":"r"}`); a.Status != command.RequestForbidden {
		t.Fatalf("answer %+v", a)
	}
}

func TestPermissionRequestRefusals(t *testing.T) {
	r := newRequestEnv(t, true, "files.write", "confirm")
	r.tool(t, "files.write", false)
	ask := `{"tool":"files.write","level":"auto","reason":"r"}`

	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictRejected, Note: "not now"}, nil)
	if _, a := r.ask(t, invIn("c"), ask); a.Status != command.RequestRefused || a.Note != "not now" {
		t.Errorf("refused: %+v", a)
	}
	r.approver.Decide = decide(ports.Decision{}, errors.New("window closed"))
	if _, a := r.ask(t, invIn("c"), ask); a.Status != command.RequestRefused {
		t.Errorf("no answer: %+v", a)
	}
}

func TestPermissionRequestGrantUnsaved(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.grants.Err = errors.New("disk full")
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeConversation}, nil)
	res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.CommandGrantUnsaved {
		t.Fatalf("result %+v", res)
	}
}

// A conversation without rules of its own gets the copy of the user's
// rules, plus the granted one.
func TestPermissionGrantsCopyTheDefaults(t *testing.T) {
	perms := &commandtest.Permissions{}
	g := &commandtest.Grants{Perms: perms, Defaults: commandtest.Rules("files.*", "auto")}
	if err := g.GrantRule(context.Background(), "new", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm}); err != nil {
		t.Fatal(err)
	}
	rules, found, _ := perms.Rules(context.Background(), "new")
	if want := commandtest.Rules("files.*", "auto", "files.write", "confirm"); !found || !slices.Equal(rules, want) {
		t.Fatalf("rules %+v", rules)
	}
	perms.Err = errors.New("locked")
	if err := g.GrantRule(context.Background(), "new", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelAuto}); err == nil {
		t.Error("unreadable rules granted")
	}
}

func TestPermissionRequestErrors(t *testing.T) {
	r := newRequestEnv(t, true, "files.*", "auto")
	r.tool(t, "files.write", false)
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r","constraints":{"folders":["Projects"]}}`); res.Status != command.StatusInvalidArgs {
		t.Errorf("relative folder: %+v", res)
	}
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"never","reason":"r"}`); res.Status != command.StatusInvalidArgs {
		t.Errorf("unknown level: %+v", res)
	}
	r.perms.Err = errors.New("locked")
	// The request itself is refused first, its conversation's rules unreadable.
	if res, _ := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`); res.Status != command.StatusForbidden {
		t.Errorf("unreadable rules: %+v", res)
	}

	// The user cancels while the dialog is open.
	c := newRequestEnv(t, false, "files.write", "confirm")
	c.tool(t, "files.write", false)
	ctx, cancel := context.WithCancel(context.Background())
	c.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
		cancel()
		return ports.Decision{}, context.Canceled
	}
	res, err := c.request.Execute(ctx, invIn("c"), json.RawMessage(`{"tool":"files.write","level":"auto","reason":"r"}`))
	if err == nil || res.Status != command.StatusCancelled {
		t.Errorf("cancelled: %+v, %v", res, err)
	}

	// Without a lookup, no tool is known.
	none := newEnv(t, command.Deps{}, command.PermissionRequestName, "auto")
	req := none.wrap(t, none.core.PermissionRequest(nil))
	res = execute(t, req, invIn("c"), `{"tool":"files.write","level":"auto","reason":"r"}`)
	if !strings.HasPrefix(res.Text(), "unknown_tool") {
		t.Errorf("without lookup: %q", res.Text())
	}
}
