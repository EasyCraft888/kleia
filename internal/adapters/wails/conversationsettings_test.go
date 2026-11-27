package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// abs is an absolute path of the platform, from its elements: under / on
// Unix, under C:\ on Windows, where /work is not absolute.
func abs(elems ...string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root}, elems...)...)
}

type convSettingsFixture struct {
	store     *memstore.Store
	svc       *wails.ConversationSettingsService
	userRules []ports.PermissionRule
	forgotten []ports.ConversationID
	knowledge ports.KnowledgeSettings
}

func newConvSettingsFixture(t *testing.T) *convSettingsFixture {
	t.Helper()
	ctx := context.Background()
	f := &convSettingsFixture{store: memstore.New(), userRules: []ports.PermissionRule{
		{Pattern: "notes.*", Level: ports.LevelAuto}, {Pattern: "email.send", Level: ports.LevelForbidden},
	}}
	if err := f.store.Save(ctx, ports.Conversation{ID: "c1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: f.userRules, Instructions: "terse"}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Save(ctx, ports.Conversation{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	f.svc = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: f.store,
		Ceiling: func() *policy.Policy {
			p, err := policy.WithDefaults(f.userRules, ports.PermissionRule{Pattern: "core.ask_user", Level: ports.LevelAuto})
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
		Tools:     func() []string { return []string{"core.ask_user", "email.send", "notes.read"} },
		Defaults:  func() []ports.PermissionRule { return f.userRules },
		Forget:    func(id ports.ConversationID) { f.forgotten = append(f.forgotten, id) },
		Knowledge: func() ports.KnowledgeSettings { return f.knowledge },
	})
	f.knowledge = ports.KnowledgeSettings{DefaultScope: "default", Scopes: []ports.KnowledgeScope{
		{ID: "default", Name: "Everything"}, {ID: "s-project", Name: "Project"},
	}}
	return f
}

func TestConversationSettingsGet(t *testing.T) {
	f := newConvSettingsFixture(t)
	v, err := f.svc.Get(context.Background(), "c1")
	want := wails.ConversationSettingsView{
		Permissions:        []wails.PermissionView{{Pattern: "notes.*", Level: "auto"}, {Pattern: "email.send", Level: "forbidden"}},
		ContaminatedGrants: []wails.GrantView{},
		Instructions:       "terse", Custom: true,
	}
	if err != nil || !reflect.DeepEqual(v, want) {
		t.Fatalf("got %+v, %v", v, err)
	}
	if v, err := f.svc.Get(context.Background(), "old"); err != nil || v.Custom || len(v.Permissions) != 0 {
		t.Fatalf("without settings: %+v, %v", v, err)
	}
}

func TestConversationSettingsSetPermissionsKeepsTheInstructions(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: " notes.* ", Level: "confirm"}, {Pattern: "email.send", Level: "forbidden"}})
	if err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if set.Instructions != "terse" || set.Permissions[0] != (ports.PermissionRule{Pattern: "notes.*", Level: ports.LevelConfirm}) {
		t.Fatalf("saved %+v", set)
	}
	if !reflect.DeepEqual(f.forgotten, []ports.ConversationID{"c1"}) {
		t.Errorf("grants forgotten for %v", f.forgotten)
	}
}

func TestConversationSettingsRefusesALooserRule(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "email.*", Level: "auto"}})
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsAboveCeiling || coded.Params["pattern"] != "email.*" || coded.Params["tool"] != "email.send" {
		t.Fatalf("got %v", err)
	}
	err = f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "x*y", Level: "auto"}})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidPattern {
		t.Fatalf("invalid: %v", err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if len(set.Permissions) != 2 || len(f.forgotten) != 0 {
		t.Errorf("a refused save changed something: %+v, forgotten %v", set, f.forgotten)
	}
}

func TestConversationSettingsResetAndInstructions(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "*", Level: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	f.userRules = append(f.userRules, ports.PermissionRule{Pattern: "web.*", Level: ports.LevelAuto})
	if err := f.svc.ResetPermissions(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetInstructions(ctx, "c1", "formal"); err != nil {
		t.Fatal(err)
	}
	set, found, _ := f.store.ConversationSettings(ctx, "c1")
	if !found || !reflect.DeepEqual(set.Permissions, f.userRules) || set.Instructions != "formal" {
		t.Fatalf("saved %+v", set)
	}
	if len(f.forgotten) != 2 {
		t.Errorf("forgotten %v, want one per permissions save", f.forgotten)
	}
}

func TestConversationSettingsUnknownConversation(t *testing.T) {
	f := newConvSettingsFixture(t)
	err := f.svc.SetInstructions(context.Background(), "nope", "x")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ConversationNotFound {
		t.Fatalf("got %v", err)
	}
	if err := f.svc.ResetPermissions(context.Background(), "nope"); err == nil || len(f.forgotten) != 0 {
		t.Fatalf("reset of an unknown conversation forgot grants: %v", f.forgotten)
	}
}

type failingSettings struct{ err error }

func (s failingSettings) ConversationSettings(context.Context, ports.ConversationID) (ports.ConversationSettings, bool, error) {
	return ports.ConversationSettings{}, false, s.err
}

func (s failingSettings) SetConversationSettings(context.Context, ports.ConversationID, ports.ConversationSettings) error {
	return s.err
}

func TestConversationSettingsStoreFailureIsCoded(t *testing.T) {
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{Store: failingSettings{errors.New("disk")}})
	if _, err := svc.Get(context.Background(), "c1"); err == nil {
		t.Fatal("no error")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.Internal {
		t.Fatalf("got %v", err)
	}
	if err := svc.SetInstructions(context.Background(), "c1", "x"); err == nil {
		t.Fatal("no error")
	}
}

func TestConversationSettingsSetScope(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetScope(ctx, "c1", " s-project "); err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if set.Scope != "s-project" || set.Instructions != "terse" || len(set.Permissions) != 2 {
		t.Fatalf("saved %+v", set)
	}
	if v, err := f.svc.Get(ctx, "c1"); err != nil || v.Scope != "s-project" || v.ScopeMissing {
		t.Fatalf("get %+v, %v", v, err)
	}
	// The scope is deleted since: the default applies, and the view says so.
	f.knowledge.Scopes = f.knowledge.Scopes[:1]
	if v, err := f.svc.Get(ctx, "c1"); err != nil || v.Scope != "s-project" || !v.ScopeMissing {
		t.Fatalf("deleted: %+v, %v", v, err)
	}
	// An unknown scope is refused, and the choice is kept.
	err := f.svc.SetScope(ctx, "c1", "s-project")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.KnowledgeScopeNotFound || c.Params["id"] != "s-project" {
		t.Fatalf("unknown scope: %v", err)
	}
	// "" goes back to the default scope.
	if err := f.svc.SetScope(ctx, "c1", ""); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.svc.Get(ctx, "c1"); v.Scope != "" || v.ScopeMissing {
		t.Fatalf("back to the default: %+v", v)
	}
	if len(f.forgotten) != 0 {
		t.Fatalf("a scope change forgets no approval: %v", f.forgotten)
	}
}

func TestConversationSettingsSetScopeUnknownConversation(t *testing.T) {
	f := newConvSettingsFixture(t)
	if err := f.svc.SetScope(context.Background(), "nope", "s-project"); err == nil {
		t.Fatal("unknown conversation")
	}
}

func TestConversationSettingsTools(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "notes.*", Level: "auto"}, {Pattern: "notes.read", Level: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.Tools(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	want := []wails.ConversationToolView{
		{Tool: "core.ask_user", Module: "core", Level: "auto", DefaultLevel: "auto", Allowed: []string{"auto", "confirm", "forbidden"}, Grantable: true},
		{Tool: "email.send", Module: "email", Level: "forbidden", DefaultLevel: "forbidden", Allowed: []string{"forbidden"}},
		{Tool: "notes.read", Module: "notes", Level: "forbidden", DefaultLevel: "auto", Differs: true, Allowed: []string{"auto", "confirm", "forbidden"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// Without settings of its own, a conversation follows the defaults.
	got, err = f.svc.Tools(ctx, "old")
	if err != nil || got[2].Level != "auto" || got[2].Differs {
		t.Fatalf("without settings: %+v, %v", got, err)
	}
	if _, err := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{Store: failingSettings{errors.New("disk")}}).Tools(ctx, "c1"); err == nil {
		t.Fatal("store failure: no error")
	}
}

func TestConversationSettingsToolWithoutModule(t *testing.T) {
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store:   memstore.New(),
		Ceiling: func() *policy.Policy { return nil },
		Tools:   func() []string { return []string{"ask_user"} },
	})
	got, err := svc.Tools(context.Background(), "c1")
	if err != nil || len(got) != 1 || got[0].Module != "" || got[0].Level != "confirm" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestConversationSettingsSetToolLevel(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetToolLevel(ctx, "c1", "notes.read", "confirm"); err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if want := append(slices.Clone(f.userRules), ports.PermissionRule{Pattern: "notes.read", Level: ports.LevelConfirm}); !reflect.DeepEqual(set.Permissions, want) || set.Instructions != "terse" {
		t.Fatalf("saved %+v", set)
	}
	// The same tool again replaces its rule.
	if err := f.svc.SetToolLevel(ctx, "c1", "notes.read", "auto"); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	if len(set.Permissions) != 3 || set.Permissions[2].Level != ports.LevelAuto {
		t.Fatalf("replaced %+v", set)
	}
	if len(f.forgotten) != 2 {
		t.Errorf("forgotten %v", f.forgotten)
	}
	// Looser than the user's: refused, nothing saved.
	err := f.svc.SetToolLevel(ctx, "c1", "email.send", "auto")
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsAboveCeiling || c.Params["tool"] != "email.send" {
		t.Fatalf("looser: %v", err)
	}
	// A conversation without settings starts from a copy of the user's rules.
	if err := f.svc.SetToolLevel(ctx, "old", "notes.read", "forbidden"); err != nil {
		t.Fatal(err)
	}
	set, found, _ := f.store.ConversationSettings(ctx, "old")
	if want := append(slices.Clone(f.userRules), ports.PermissionRule{Pattern: "notes.read", Level: ports.LevelForbidden}); !found || !reflect.DeepEqual(set.Permissions, want) {
		t.Fatalf("old: %+v", set)
	}
	if err := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{Store: failingSettings{errors.New("disk")}}).SetToolLevel(ctx, "c1", "x.y", "auto"); err == nil {
		t.Fatal("store failure: no error")
	}
}

func TestConversationSettingsScopes(t *testing.T) {
	f := newConvSettingsFixture(t)
	want := []wails.ConversationScopeView{{ID: "default", Name: "Everything", Default: true}, {ID: "s-project", Name: "Project"}}
	if got := f.svc.Scopes(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if got := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{}).Scopes(); len(got) != 0 || got == nil {
		t.Fatalf("no knowledge: %#v", got)
	}
}

// TestConversationSettingsConstraints: a conversation's rule keeps its
// constraints, shown back; invalid ones are refused with their code.
func TestConversationSettingsConstraints(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	rules := []wails.PermissionView{
		{Pattern: "notes.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{abs("p")}, Outside: "confirm"}},
		{Pattern: "email.send", Level: "forbidden"},
	}
	if err := f.svc.SetPermissions(ctx, "c1", rules); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Get(ctx, "c1")
	if err != nil || !reflect.DeepEqual(v.Permissions, rules) {
		t.Fatalf("got %+v, %v", v.Permissions, err)
	}
	rules[0].Constraints = &wails.ConstraintsView{Outside: "auto", Folders: []string{abs("p")}}
	err = f.svc.SetPermissions(ctx, "c1", rules)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["kind"] != "outside" {
		t.Fatalf("invalid: %v", err)
	}
}

// constrainedFixture: the user's files.* rule is automatic inside /work,
// asks outside; the conversation c1 holds a copy of the user's rules.
func constrainedFixture(t *testing.T) *convSettingsFixture {
	t.Helper()
	f := newConvSettingsFixture(t)
	f.userRules = []ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{abs("work")}, Outside: ports.LevelConfirm}},
		{Pattern: "email.send", Level: ports.LevelForbidden},
	}
	ctx := context.Background()
	if err := f.store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: ports.ClonePermissions(f.userRules)}); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestConversationSettingsToolsShowTheConstraints: each tool shows the
// constraints of the conversation's rule and of the user's (E27-3).
func TestConversationSettingsToolsShowTheConstraints(t *testing.T) {
	f := constrainedFixture(t)
	ctx := context.Background()
	f.svc = withTools(t, f, "files.create", "email.send")
	work := &wails.ConstraintsView{Folders: []string{abs("work")}, Outside: "confirm"}
	for _, id := range []string{"c1", "old"} {
		got, err := f.svc.Tools(ctx, id)
		if err != nil || !reflect.DeepEqual(got[0].Constraints, work) || !reflect.DeepEqual(got[0].CeilingConstraints, work) {
			t.Fatalf("%s: %+v, %v", id, got, err)
		}
		if got[1].Constraints != nil || got[1].CeilingConstraints != nil {
			t.Fatalf("%s: email.send has none: %+v", id, got[1])
		}
	}
}

// TestConversationSettingsSetToolLevelKeepsTheConstraints: a level given
// to one tool keeps the constraints of the wildcard rule it takes over from.
func TestConversationSettingsSetToolLevelKeepsTheConstraints(t *testing.T) {
	f := constrainedFixture(t)
	ctx := context.Background()
	f.svc = withTools(t, f, "files.create", "email.send")
	if err := f.svc.SetToolLevel(ctx, "c1", "files.create", "confirm"); err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	got := set.Permissions[2]
	if got.Pattern != "files.create" || got.Level != ports.LevelConfirm || got.Constraints == nil || got.Constraints.Folders[0] != abs("work") {
		t.Fatalf("saved %+v", set.Permissions)
	}
	// Forbidden takes none.
	if err := f.svc.SetToolLevel(ctx, "c1", "files.create", "forbidden"); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	if set.Permissions[2].Constraints != nil {
		t.Fatalf("forbidden kept %+v", set.Permissions[2].Constraints)
	}
	// Leaving forbidden takes them again from the wildcard rule.
	if err := f.svc.SetToolLevel(ctx, "c1", "files.create", "confirm"); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	if c := set.Permissions[2].Constraints; c == nil || c.Folders[0] != abs("work") {
		t.Fatalf("leaving forbidden: %+v", set.Permissions[2])
	}
	// An exact rule whose constraints the user removed keeps none.
	if err := f.svc.SetToolConstraints(ctx, "c1", "files.create", nil); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetToolLevel(ctx, "c1", "files.create", "auto"); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	if set.Permissions[2].Constraints != nil {
		t.Fatalf("removed constraints came back: %+v", set.Permissions[2])
	}
	// Resetting copies the user's constraints, sharing nothing with them.
	if err := f.svc.ResetPermissions(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	set.Permissions[0].Constraints.Folders[0] = abs("changed")
	if f.userRules[0].Constraints.Folders[0] != abs("work") {
		t.Fatal("the reset shares the user's constraints")
	}
}

// TestConversationSettingsSetToolConstraints: a tool's constraints are
// set on its exact rule, at its current level, removed with nil, and
// invalid ones refused with their code.
func TestConversationSettingsSetToolConstraints(t *testing.T) {
	f := constrainedFixture(t)
	ctx := context.Background()
	f.svc = withTools(t, f, "files.create", "email.send")
	narrow := &wails.ConstraintsView{Folders: []string{abs("work", "docs")}, Outside: "forbidden"}
	if err := f.svc.SetToolConstraints(ctx, "c1", "files.create", narrow); err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	want := ports.PermissionRule{Pattern: "files.create", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{abs("work", "docs")}, Outside: ports.LevelForbidden}}
	if len(set.Permissions) != 3 || !reflect.DeepEqual(set.Permissions[2], want) {
		t.Fatalf("saved %+v", set.Permissions)
	}
	tools, _ := f.svc.Tools(ctx, "c1")
	if !reflect.DeepEqual(tools[0].Constraints, narrow) || tools[0].CeilingConstraints.Folders[0] != abs("work") {
		t.Fatalf("shown %+v", tools[0])
	}
	// The exact rule keeps its level; nil removes its constraints.
	if err := f.svc.SetToolConstraints(ctx, "c1", "files.create", nil); err != nil {
		t.Fatal(err)
	}
	set, _, _ = f.store.ConversationSettings(ctx, "c1")
	if len(set.Permissions) != 3 || set.Permissions[2].Constraints != nil || set.Permissions[2].Level != ports.LevelAuto {
		t.Fatalf("removed %+v", set.Permissions)
	}
	// Invalid: a relative folder, constraints on a forbidden tool.
	err := f.svc.SetToolConstraints(ctx, "c1", "files.create", &wails.ConstraintsView{Folders: []string{"rel"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidConstraint || c.Params["kind"] != "folders" {
		t.Fatalf("relative: %v", err)
	}
	err = f.svc.SetToolConstraints(ctx, "c1", "email.send", &wails.ConstraintsView{Recipients: []string{"@acme.com"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidConstraint || c.Params["kind"] != "level" {
		t.Fatalf("forbidden: %v", err)
	}
	// A conversation without settings starts from a copy of the user's rules.
	if err := f.svc.SetToolConstraints(ctx, "old", "files.create", narrow); err != nil {
		t.Fatal(err)
	}
	set, found, _ := f.store.ConversationSettings(ctx, "old")
	if !found || len(set.Permissions) != 3 || set.Permissions[2].Level != ports.LevelAuto {
		t.Fatalf("old: %+v", set)
	}
	if err := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{Store: failingSettings{errors.New("disk")}}).SetToolConstraints(ctx, "c1", "x.y", nil); err == nil {
		t.Fatal("store failure: no error")
	}
}

func TestConversationSettingsAccountsAndFolderPicker(t *testing.T) {
	none := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{})
	if got := none.Accounts(); got == nil || len(got) != 0 {
		t.Fatalf("no accounts: %#v", got)
	}
	if got, err := none.PickFolder(); got != "" || err != nil {
		t.Fatalf("no picker: %q, %v", got, err)
	}
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Accounts:   func() []string { return []string{"perso", "work"} },
		PickFolder: func() (string, error) { return "/picked", nil },
	})
	if got := svc.Accounts(); !reflect.DeepEqual(got, []string{"perso", "work"}) {
		t.Fatalf("accounts %v", got)
	}
	if got, err := svc.PickFolder(); got != "/picked" || err != nil {
		t.Fatalf("picked %q, %v", got, err)
	}
	failing := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{PickFolder: func() (string, error) { return "", errors.New("dialog") }})
	if _, err := failing.PickFolder(); err == nil {
		t.Fatal("picker failure: no error")
	}
}

// withTools is the fixture's service with other registered tools.
func withTools(t *testing.T, f *convSettingsFixture, tools ...string) *wails.ConversationSettingsService {
	t.Helper()
	return wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: f.store,
		Ceiling: func() *policy.Policy {
			p, err := policy.New(f.userRules)
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
		Tools:    func() []string { return tools },
		Defaults: func() []ports.PermissionRule { return f.userRules },
		Kinds:    testKinds(tools...),
	})
}

// testKinds: the files tools declare folders, email.send accounts and
// recipients, the other email tools accounts, the rest nothing.
func testKinds(tools ...string) wails.ToolKinds {
	return func() map[string][]string {
		out := map[string][]string{}
		for _, tool := range tools {
			switch {
			case strings.HasPrefix(tool, "files."):
				out[tool] = []string{"folders"}
			case tool == "email.send":
				out[tool] = []string{"accounts", "recipients"}
			case strings.HasPrefix(tool, "email."):
				out[tool] = []string{"accounts"}
			default:
				out[tool] = []string{}
			}
		}
		return out
	}
}

// TestConversationSettingsConstraintsOfTheToolsKinds: a tool shows, counts
// and carries over only the kinds it declares, and a kind no tool of a
// pattern declares is refused at save.
func TestConversationSettingsConstraintsOfTheToolsKinds(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	wide := &ports.Constraints{Folders: []string{abs("work")}, Recipients: []string{"@acme.com"}, Outside: ports.LevelConfirm}
	f.userRules = []ports.PermissionRule{{Pattern: "*", Level: ports.LevelAuto, Constraints: wide}}
	if err := f.store.SetConversationSettings(ctx, "c1", ports.ConversationSettings{Permissions: ports.ClonePermissions(f.userRules)}); err != nil {
		t.Fatal(err)
	}
	f.svc = withTools(t, f, "files.create", "notes.read")
	got, err := f.svc.Tools(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	folders := &wails.ConstraintsView{Folders: []string{abs("work")}, Outside: "confirm"}
	if !reflect.DeepEqual(got[0].Constraints, folders) || !reflect.DeepEqual(got[0].CeilingConstraints, folders) || !reflect.DeepEqual(got[0].Kinds, []string{"folders"}) {
		t.Fatalf("files.create: %+v", got[0])
	}
	if got[1].Constraints != nil || got[1].CeilingConstraints != nil || len(got[1].Kinds) != 0 {
		t.Fatalf("notes.read declares nothing: %+v", got[1])
	}
	if err := f.svc.SetToolLevel(ctx, "c1", "files.create", "confirm"); err != nil {
		t.Fatal(err)
	}
	set, _, _ := f.store.ConversationSettings(ctx, "c1")
	if c := set.Permissions[1].Constraints; c == nil || len(c.Recipients) != 0 || c.Folders[0] != abs("work") {
		t.Fatalf("carried over %+v", set.Permissions[1])
	}
	// No registered tool of notes.* declares folders: refused.
	err = f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "notes.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{abs("p")}}}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidConstraint || c.Params["pattern"] != "notes.*" || c.Params["kind"] != "folders" {
		t.Fatalf("kind: %v", err)
	}
	err = f.svc.SetToolConstraints(ctx, "c1", "files.create", &wails.ConstraintsView{Accounts: []string{"work"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidConstraint || c.Params["kind"] != "accounts" {
		t.Fatalf("tool kind: %v", err)
	}
	// A pattern matching no registered tool is not checked.
	if err := f.svc.SetPermissions(ctx, "c1", []wails.PermissionView{{Pattern: "email.*", Level: "confirm", Constraints: &wails.ConstraintsView{Accounts: []string{"work"}}}}); err != nil {
		t.Fatalf("unmatched: %v", err)
	}
}

// The dedicated grants of contaminated conversations are set apart from
// the rules (ADR 0079), checked, and keep the rest of the settings.
func TestConversationSettingsContaminatedGrants(t *testing.T) {
	f := newConvSettingsFixture(t)
	ctx := context.Background()
	if err := f.svc.SetContaminatedGrants(ctx, "c1", []wails.GrantView{{Tool: " email.send "}, {Tool: "files.write", Folders: []string{abs("home", "me")}}}); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Get(ctx, "c1")
	if err != nil || len(v.ContaminatedGrants) != 2 || v.ContaminatedGrants[0].Tool != "email.send" ||
		v.ContaminatedGrants[1].Folders[0] != abs("home", "me") || v.Instructions != "terse" || len(v.Permissions) != 2 {
		t.Fatalf("%+v, %v", v, err)
	}
	err = f.svc.SetContaminatedGrants(ctx, "c1", []wails.GrantView{{Tool: "files.*"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidGrant {
		t.Fatalf("a pattern: %v", err)
	}
}

// The panel offers a dedicated grant for the grantable tools only, and its
// save refuses another (ADR 0079).
func TestConversationGrantsOnlyForGrantableTools(t *testing.T) {
	f := newConvSettingsFixture(t)
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: f.store, Grantable: func(tool string) bool { return tool != "notes.create" },
		Ceiling: func() *policy.Policy { return nil }, Tools: func() []string { return []string{"notes.create"} },
	})
	if tools, err := svc.Tools(context.Background(), "c1"); err != nil || len(tools) != 1 || tools[0].Grantable {
		t.Fatalf("%+v %v", tools, err)
	}
	err := svc.SetContaminatedGrants(context.Background(), "c1", []wails.GrantView{{Tool: "notes.create"}})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsInvalidGrant {
		t.Fatalf("%v", err)
	}
}
