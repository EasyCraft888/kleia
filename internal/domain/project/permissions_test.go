package project_test

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// permsFixture is a service whose user's rules are files.* auto and
// email.send confirm, with a project "p" holding the conversations "a" and
// "b"; forgotten are the conversations whose session approvals went.
type permsFixture struct {
	svc       *project.Service
	store     *store
	settings  *settings
	forgotten []ports.ConversationID
}

func newPermsFixture(t *testing.T) *permsFixture {
	t.Helper()
	f := &permsFixture{settings: &settings{m: map[ports.ConversationID]ports.ConversationSettings{
		"a": {Project: "p"}, "b": {Project: "p"}, "out": {},
	}}}
	f.store = &store{projects: map[ports.ProjectID]ports.Project{"p": {ID: "p", Name: "Acme"}}, settings: f.settings}
	user, err := policy.New([]ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto}, {Pattern: "email.send", Level: ports.LevelConfirm}})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := project.New(project.Deps{
		Store: f.store, Settings: f.settings,
		Open: func(context.Context, func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
			return "", errors.New("unused")
		},
		DeleteConversation: func(context.Context, ports.ConversationID) error { return nil },
		Forget:             func(id ports.ConversationID) { f.forgotten = append(f.forgotten, id) },
		Ceiling:            func() *policy.Policy { return user },
		Tools:              func() []string { return []string{"files.read", "files.write", "email.send"} },
	})
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

func (f *permsFixture) rules(t *testing.T) []ports.PermissionRule {
	t.Helper()
	p, err := f.svc.Get(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	return p.Permissions
}

func TestAProjectsRulesMayOnlyRestrictTheUsers(t *testing.T) {
	ctx := context.Background()
	f := newPermsFixture(t)
	if err := f.svc.SetToolLevel(ctx, "p", "email.send", ports.LevelAuto); code(err) != errcode.SettingsAboveCeiling {
		t.Fatalf("looser than the user's: %v", err)
	}
	if err := f.svc.SetPermissions(ctx, "p", []ports.PermissionRule{{Pattern: "bad pattern", Level: ports.LevelAuto}}); code(err) != errcode.SettingsInvalidPattern {
		t.Fatalf("invalid: %v", err)
	}
	if len(f.rules(t)) != 0 || len(f.forgotten) != 0 {
		t.Fatalf("a refused change saves nothing: %+v, %v", f.rules(t), f.forgotten)
	}
	if err := f.svc.SetToolLevel(ctx, "p", "files.write", ports.LevelConfirm); err != nil {
		t.Fatal(err)
	}
	if got := f.rules(t); !slices.Equal(got, []ports.PermissionRule{{Pattern: "files.write", Level: ports.LevelConfirm}}) {
		t.Fatalf("rules %+v", got)
	}
	slices.Sort(f.forgotten)
	if !slices.Equal(f.forgotten, []ports.ConversationID{"a", "b"}) {
		t.Fatalf("the project's conversations forget their session approvals: %v", f.forgotten)
	}
	if err := f.svc.SetPermissions(ctx, "p", nil); err != nil || len(f.rules(t)) != 0 {
		t.Fatalf("cleared: %+v, %v", f.rules(t), err)
	}
	if err := f.svc.SetToolLevel(ctx, "nope", "files.write", ports.LevelConfirm); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
}

func TestAProjectsToolConstraints(t *testing.T) {
	ctx := context.Background()
	f := newPermsFixture(t)
	c := &ports.Constraints{Folders: []string{platformAbs("home", "me", "Acme")}, Outside: ports.LevelForbidden}
	if err := f.svc.SetToolConstraints(ctx, "p", "files.write", c); err != nil {
		t.Fatal(err)
	}
	got := f.rules(t)
	if len(got) != 1 || got[0].Level != ports.LevelAuto || got[0].Constraints == nil || got[0].Constraints.Outside != ports.LevelForbidden {
		t.Fatalf("added at the tool's level: %+v", got)
	}
	if err := f.svc.SetToolConstraints(ctx, "p", "files.write", nil); err != nil || f.rules(t)[0].Constraints != nil {
		t.Fatalf("removed: %+v, %v", f.rules(t), err)
	}
	levels, _, err := f.svc.ToolLevels(ctx, "p")
	if err != nil || len(levels) != 3 {
		t.Fatalf("levels %+v, %v", levels, err)
	}
	if _, _, err := f.svc.ToolLevels(ctx, "nope"); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
}

func TestAProjectsDedicatedGrants(t *testing.T) {
	ctx := context.Background()
	f := newPermsFixture(t)
	if err := f.svc.SetContaminatedGrants(ctx, "p", []ports.Grant{{Tool: "files.*"}}); code(err) != errcode.SettingsInvalidGrant {
		t.Fatalf("a pattern is not a grant: %v", err)
	}
	if err := f.svc.GrantContaminated(ctx, "p", ports.Grant{Tool: "files.write"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.GrantContaminated(ctx, "p", ports.Grant{Tool: "files.read"}); err != nil {
		t.Fatal(err)
	}
	p, _ := f.svc.Get(ctx, "p")
	if len(p.ContaminatedGrants) != 2 {
		t.Fatalf("grants %+v", p.ContaminatedGrants)
	}
	if err := f.svc.GrantContaminated(ctx, "nope", ports.Grant{Tool: "files.read"}); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
	if err := f.svc.GrantRule(ctx, "p", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm}); err != nil {
		t.Fatal(err)
	}
	f.store.err = errors.New("disk")
	if err := f.svc.SetContaminatedGrants(ctx, "p", nil); err == nil {
		t.Fatal("a store that fails fails the forgetting")
	}
}

func TestACeilingFoldsTheProjectIn(t *testing.T) {
	ctx := context.Background()
	f := newPermsFixture(t)
	if err := f.svc.SetToolLevel(ctx, "p", "files.write", ports.LevelForbidden); err != nil {
		t.Fatal(err)
	}
	f.settings.m["out"] = ports.ConversationSettings{
		Permissions:        []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto}},
		ContaminatedGrants: []ports.Grant{{Tool: "files.write"}, {Tool: "files.read"}},
	}
	id := ports.ProjectID("p")
	report, err := f.svc.Move(ctx, "out", &id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(report.DroppedRules, []string{"files.*"}) || !slices.Equal(report.DroppedGrants, []string{"files.write"}) {
		t.Fatalf("the move re-applies the project's ceiling: %+v", report)
	}
}

func TestGrantsGoToTheConversationsProject(t *testing.T) {
	ctx := context.Background()
	f := newPermsFixture(t)
	base := &baseGrants{}
	g := project.NewGrants(base, project.NewResolver(f.settings, f.store), func() *project.Service { return f.svc })
	if err := g.GrantProjectRule(ctx, "a", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm}); err != nil {
		t.Fatal(err)
	}
	if got := f.rules(t); len(got) != 1 {
		t.Fatalf("project rules %+v", got)
	}
	if err := g.GrantContaminated(ctx, "a", ports.Grant{Tool: "files.write"}, ports.ScopeProject); err != nil {
		t.Fatal(err)
	}
	if err := g.GrantContaminated(ctx, "a", ports.Grant{Tool: "files.write"}, ports.ScopeConversation); err != nil || base.scopes[0] != ports.ScopeConversation {
		t.Fatalf("any other scope goes to the base: %v %v", base.scopes, err)
	}
	if err := g.GrantProjectRule(ctx, "out", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm}); err == nil {
		t.Fatal("a conversation in no project saves no project rule")
	}
	if err := g.GrantContaminated(ctx, "out", ports.Grant{Tool: "files.write"}, ports.ScopeProject); err == nil {
		t.Fatal("a conversation in no project saves no project grant")
	}
	f.settings.err = errors.New("disk")
	if err := g.GrantProjectRule(ctx, "a", ports.PermissionRule{Pattern: "files.write", Level: ports.LevelConfirm}); err == nil {
		t.Fatal("a lookup that fails saves nothing")
	}
}

// baseGrants records the scopes of the grants it is given.
type baseGrants struct{ scopes []ports.Scope }

func (b *baseGrants) GrantRule(context.Context, ports.ConversationID, ports.PermissionRule) error {
	return nil
}

func (b *baseGrants) GrantProjectRule(context.Context, ports.ConversationID, ports.PermissionRule) error {
	return errors.New("base saves no project rule")
}

func (b *baseGrants) GrantContaminated(_ context.Context, _ ports.ConversationID, _ ports.Grant, scope ports.Scope) error {
	b.scopes = append(b.scopes, scope)
	return nil
}

// platformAbs is an absolute path of the platform, from its elements: a
// folder constraint must be absolute, and "/home" is not on Windows.
func platformAbs(elems ...string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root}, elems...)...)
}
