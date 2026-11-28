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

// projectsOf is a ports.ConversationProjects over a map; err fails every
// lookup.
type projectsOf struct {
	of  map[ports.ConversationID]ports.Project
	err error
}

func (p *projectsOf) ProjectOf(_ context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	if p.err != nil {
		return ports.Project{}, false, p.err
	}
	pr, ok := p.of[id]
	return pr, ok, nil
}

// projectEnv is a request env whose conversation "c" belongs to a project
// holding rules and grants.
func projectEnv(t *testing.T, project ports.Project, rules ...string) (*requestEnv, *projectsOf) {
	t.Helper()
	of := &projectsOf{of: map[ports.ConversationID]ports.Project{"c": project}}
	r := newRequestEnvWith(t, command.Deps{Projects: of}, true, rules...)
	return r, of
}

func TestAProjectRuleIsACeilingOfItsConversations(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p", Permissions: commandtest.Rules("files.write", "confirm")}, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto")...)
	write := r.tool(t, "files.write", false)
	if res := execute(t, write, invIn("c"), pathArgs(abs("tmp", "a"))); res.Decision != ports.DecisionApproved || len(r.approver.Requests()) != 1 {
		t.Fatalf("in the project: %+v", res)
	}
	r.perms.Set("other", convRules("files.*", "auto")...)
	if res := execute(t, write, invIn("other"), pathArgs(abs("tmp", "a"))); res.Decision != ports.DecisionAuto {
		t.Fatalf("outside the project: %+v", res)
	}
}

func TestAProjectThatCannotBeReadRefusesTheCall(t *testing.T) {
	r, of := projectEnv(t, ports.Project{ID: "p"}, "files.*", "auto")
	of.err = errors.New("disk")
	write := r.tool(t, "files.write", false)
	res := execute(t, write, invIn("c"), pathArgs(abs("tmp", "a")))
	if res.Status != command.StatusForbidden || res.Error == nil || res.Error.Code != errcode.CommandProjectUnavailable {
		t.Fatalf("result %+v", res)
	}
	// permissions.request itself is refused by the same lookup.
	if res, err := r.request.Execute(context.Background(), invIn("c"), []byte(`{"tool":"files.write","level":"auto","reason":"x"}`)); err != nil || res.Status == command.StatusSuccess {
		t.Fatalf("request under an unreadable project: %+v, %v", res, err)
	}
}

func TestARequestForAToolTheProjectForbidsIsForbidden(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p", Permissions: commandtest.Rules("email.send", "forbidden")}, "email.send", "confirm")
	r.perms.Set("c", convRules("email.send", "confirm")...)
	r.tool(t, "email.send", false)
	_, a := r.ask(t, invIn("c"), `{"tool":"email.send","level":"confirm","reason":"x"}`)
	if a.Status != command.RequestForbidden || len(r.approver.Requests()) != 0 {
		t.Fatalf("answer %+v after %d dialogs", a, len(r.approver.Requests()))
	}
}

func TestARequestInAProjectOffersAndSavesThisProject(t *testing.T) {
	cases := map[string]struct {
		project []string
		scopes  []ports.Scope
		above   bool
	}{
		"within the project's ceiling": {nil, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeProject}, false},
		"above the project's ceiling":  {[]string{"files.write", "confirm"}, []ports.Scope{ports.ScopeOnce, ports.ScopeProject}, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, _ := projectEnv(t, ports.Project{ID: "p", Permissions: commandtest.Rules(tc.project...)}, "files.*", "auto")
			r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
			r.tool(t, "files.write", false)
			r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject}, nil)
			_, a := r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"x"}`)
			req := r.approver.Requests()[0]
			if !slices.Equal(req.Scopes, tc.scopes) || req.Permission.AboveCeiling != tc.above {
				t.Fatalf("offered %v, above %v", req.Scopes, req.Permission.AboveCeiling)
			}
			if a.Status != command.RequestGranted || a.Scope != ports.ScopeProject {
				t.Fatalf("answer %+v", a)
			}
			if !slices.ContainsFunc(r.grants.ProjectRules, func(p ports.PermissionRule) bool { return p.Pattern == "files.write" && p.Level == ports.LevelAuto }) {
				t.Fatalf("project rules %+v", r.grants.ProjectRules)
			}
			rules, _, _ := r.perms.Rules(context.Background(), "c")
			if !slices.ContainsFunc(rules, func(p ports.PermissionRule) bool { return p.Pattern == "files.write" && p.Level == ports.LevelAuto }) {
				t.Fatalf("the conversation that asked gets it too: %+v", rules)
			}
			if e := r.journal.Entries(); e[len(e)-1].Grant == nil || e[len(e)-1].Grant.Scope != ports.ScopeProject {
				t.Fatalf("journal %+v", e)
			}
		})
	}
}

func TestARequestAboveTheUsersRulesNeverOffersTheProject(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p"}, "files.*", "confirm")
	r.perms.Set("c", convRules("files.*", "confirm")...)
	r.tool(t, "files.write", false)
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictRejected}, nil)
	r.ask(t, invIn("c"), `{"tool":"files.write","level":"auto","reason":"x"}`)
	if got := r.approver.Requests()[0].Scopes; !slices.Equal(got, []ports.Scope{ports.ScopeOnce}) {
		t.Fatalf("offered %v", got)
	}
}

func TestAContaminatedProjectRequestSavesTheProjectsDedicatedGrant(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p"}, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject, EvenContaminated: true}, nil)
	inv := invIn("c")
	inv.Contaminated = true
	_, a := r.ask(t, inv, `{"tool":"files.write","level":"auto","reason":"x"}`)
	if got := r.approver.Requests()[0].Scopes; !slices.Equal(got, []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeProject, ports.ScopeDefaults}) {
		t.Fatalf("offered %v", got)
	}
	if a.Status != command.RequestGranted || a.Scope != ports.ScopeProject || len(r.grants.ProjectGrants) != 1 {
		t.Fatalf("answer %+v, project grants %+v", a, r.grants.ProjectGrants)
	}
}

func TestAProjectGrantThatCannotBeSavedFails(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p"}, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto", "files.write", "confirm")...)
	r.tool(t, "files.write", false)
	r.grants.ProjectErr = errors.New("disk")
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject}, nil)
	res, err := r.request.Execute(context.Background(), invIn("c"), []byte(`{"tool":"files.write","level":"auto","reason":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status == command.StatusSuccess {
		t.Fatalf("an unsaved grant is not granted: %+v", res)
	}
}

func TestAContaminatedCallMaySaveTheProjectsDedicatedGrant(t *testing.T) {
	r, _ := projectEnv(t, ports.Project{ID: "p"}, "files.*", "auto")
	r.perms.Set("c", convRules("files.*", "auto")...)
	write := r.tool(t, "files.write", false)
	r.approver.Decide = decide(ports.Decision{Verdict: ports.VerdictApproved, Scope: ports.ScopeProject, EvenContaminated: true}, nil)
	inv := invIn("c")
	inv.Contaminated = true
	res := execute(t, write, inv, pathArgs(abs("tmp", "a")))
	if res.Status != command.StatusSuccess || len(r.grants.ProjectGrants) != 1 {
		t.Fatalf("result %+v, project grants %+v", res, r.grants.ProjectGrants)
	}
	if got := r.approver.Requests()[0].Scopes; !slices.Contains(got, ports.ScopeProject) {
		t.Fatalf("offered %v", got)
	}
}
