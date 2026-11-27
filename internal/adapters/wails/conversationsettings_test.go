package wails_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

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
		Permissions:  []wails.PermissionView{{Pattern: "notes.*", Level: "auto"}, {Pattern: "email.send", Level: "forbidden"}},
		Instructions: "terse", Custom: true,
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
		{Tool: "core.ask_user", Module: "core", Level: "auto", DefaultLevel: "auto", Allowed: []string{"auto", "confirm", "forbidden"}},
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
		{Pattern: "notes.*", Level: "auto", Constraints: &wails.ConstraintsView{Folders: []string{"/p"}, Outside: "confirm"}},
		{Pattern: "email.send", Level: "forbidden"},
	}
	if err := f.svc.SetPermissions(ctx, "c1", rules); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.Get(ctx, "c1")
	if err != nil || !reflect.DeepEqual(v.Permissions, rules) {
		t.Fatalf("got %+v, %v", v.Permissions, err)
	}
	rules[0].Constraints = &wails.ConstraintsView{Outside: "auto", Folders: []string{"/p"}}
	err = f.svc.SetPermissions(ctx, "c1", rules)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["kind"] != "outside" {
		t.Fatalf("invalid: %v", err)
	}
}
