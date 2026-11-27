package policy_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// userAndProject is the user's policy (files.* auto, email.send confirm,
// permissions.request a built-in default) under a project's rules.
func userAndProject(t *testing.T, project ...string) *policy.Policy {
	t.Helper()
	user, err := policy.WithDefaults(rules("files.*", "auto", "email.send", "confirm"), ports.PermissionRule{Pattern: "permissions.request", Level: ports.LevelAuto})
	if err != nil {
		t.Fatal(err)
	}
	p, err := user.WithProject(rules(project...), nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProjectIsACeilingBetweenTheUserAndTheConversation(t *testing.T) {
	p := userAndProject(t, "files.write", "confirm", "email.*", "forbidden")
	if !p.InProject() {
		t.Fatal("a project side is a project")
	}
	cases := map[string]policy.Match{
		"files.read":          {Level: ports.LevelAuto, Pattern: "files.*"},        // no project rule: the user's
		"files.write":         {Level: ports.LevelConfirm, Pattern: "files.write"}, // stricter project
		"email.send":          {Level: ports.LevelForbidden, Pattern: "email.*"},
		"permissions.request": {Level: ports.LevelAuto, Pattern: "permissions.request"}, // built-in default on both sides
		"notes.create":        {Level: ports.LevelConfirm},                              // no rule anywhere
	}
	for tool, want := range cases {
		if got := p.Level(tool); got != want {
			t.Errorf("%s: %+v, want %+v", tool, got, want)
		}
	}
	// A conversation under the project: the strictest of the three.
	conv, err := p.Within(rules("files.*", "auto", "files.read", "confirm"))
	if err != nil {
		t.Fatal(err)
	}
	if got := conv.Level("files.read"); got.Level != ports.LevelConfirm || got.Pattern != "files.read" {
		t.Errorf("conversation's restriction: %+v", got)
	}
	if got := conv.Level("files.write"); got.Level != ports.LevelConfirm || got.Pattern != "files.write" {
		t.Errorf("project's ceiling: %+v", got)
	}
	// A project looser than the user never loosens them.
	loose := userAndProject(t, "email.send", "auto")
	if got := loose.Level("email.send"); got.Level != ports.LevelConfirm {
		t.Errorf("a project cannot loosen the user's: %+v", got)
	}
	var none *policy.Policy
	if none.InProject() {
		t.Error("a nil policy is in no project")
	}
	if _, err := none.WithProject(rules("bad pattern", "auto"), nil); err == nil {
		t.Error("an invalid project rule is an error")
	}
}

func TestProjectConstraintsBoundItsConversations(t *testing.T) {
	user, _ := policy.New(rules("files.*", "auto"))
	p, err := user.WithProject([]ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelAuto,
		Constraints: &ports.Constraints{Folders: []string{abs("home", "me", "Acme")}, Outside: ports.LevelForbidden}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Constrained("files.write") || p.Constrained("files.read") {
		t.Error("the project's constraints are the tool's")
	}
	in := p.LevelOf("files.write", &ports.Targets{Folders: []string{abs("home", "me", "Acme", "a.md")}})
	out := p.LevelOf("files.write", &ports.Targets{Folders: []string{"/tmp/a.md"}})
	if in.Level != ports.LevelAuto || out.Level != ports.LevelForbidden || !out.Outside {
		t.Errorf("inside %+v, outside %+v", in, out)
	}
	bounds, ok := p.GrantBounds("files.write")
	if !ok || bounds == nil || !slices.Equal(bounds.Folders, []string{abs("home", "me", "Acme")}) {
		t.Errorf("bounds %+v %v", bounds, ok)
	}
}

func TestProjectGrantsFollowTheChain(t *testing.T) {
	user, _ := policy.New(rules("files.*", "auto", "email.send", "confirm"))
	user = user.WithGrants([]ports.Grant{{Tool: "email.send"}, {Tool: "files.read"}})
	p, err := user.WithProject(rules("files.read", "confirm"), []ports.Grant{{Tool: "files.write"}})
	if err != nil {
		t.Fatal(err)
	}
	if scope, ok := p.Dedicated("files.write", nil, nil); !ok || scope != ports.ScopeProject {
		t.Errorf("the project's grant: %q %v", scope, ok)
	}
	if scope, ok := p.Dedicated("email.send", nil, nil); !ok || scope != ports.ScopeDefaults {
		t.Errorf("the user's grant still covers the project: %q %v", scope, ok)
	}
	// The project made files.read stricter than the user's: their grant
	// does not cover it.
	if _, ok := p.Dedicated("files.read", nil, nil); ok {
		t.Error("the project's restriction must win over the user's grant")
	}
	// The conversation made files.write stricter than the ceiling: the
	// project's grant does not cover it; its own does.
	conv, _ := p.Within(rules("files.*", "auto", "files.write", "confirm"))
	if _, ok := conv.Dedicated("files.write", nil, nil); ok {
		t.Error("the conversation's restriction must win over the project's grant")
	}
	if scope, ok := conv.Dedicated("files.write", nil, []ports.Grant{{Tool: "files.write"}}); !ok || scope != ports.ScopeConversation {
		t.Errorf("the conversation's own grant: %q %v", scope, ok)
	}
}

func TestProjectConversationsOfferTheProjectWhenContaminated(t *testing.T) {
	p := userAndProject(t)
	res := p.Resolve(policy.Call{Tool: "files.write", SideEffect: true, Contaminated: true})
	want := []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeProject, ports.ScopeDefaults}
	if !slices.Equal(res.Scopes, want) {
		t.Errorf("scopes %v, want %v", res.Scopes, want)
	}
	user, _ := policy.New(rules("files.*", "auto"))
	if res := user.Resolve(policy.Call{Tool: "files.write", SideEffect: true, Contaminated: true}); slices.Contains(res.Scopes, ports.ScopeProject) {
		t.Errorf("no project, no project scope: %v", res.Scopes)
	}
}

func TestProjectLevels(t *testing.T) {
	user, _ := policy.New(rules("files.*", "auto", "email.send", "confirm"))
	levels, err := user.ProjectLevels(rules("files.write", "confirm"), []string{"files.read", "files.write", "email.send"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]policy.ToolLevel{}
	for _, l := range levels {
		got[l.Tool] = l
	}
	if l := got["files.read"]; l.Level != ports.LevelAuto || l.Differs() {
		t.Errorf("files.read %+v", l)
	}
	if l := got["files.write"]; l.Level != ports.LevelConfirm || l.Default != ports.LevelAuto || !l.Differs() {
		t.Errorf("files.write %+v", l)
	}
	if l := got["email.send"]; !slices.Equal(l.Allowed, []ports.PermissionLevel{ports.LevelConfirm, ports.LevelForbidden}) {
		t.Errorf("email.send allowed %v", l.Allowed)
	}
	if _, err := user.ProjectLevels(rules("bad pattern", "auto"), nil); err == nil {
		t.Error("invalid project rules are an error")
	}
}
