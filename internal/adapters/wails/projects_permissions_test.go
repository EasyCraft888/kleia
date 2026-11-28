package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// projectPermsFixture is the project service and the conversation settings
// service over one kleia.db, the user's rules files.* auto and email.send
// confirm, and a project "Acme" holding the conversation conv.
type projectPermsFixture struct {
	projects  *wails.ProjectService
	convs     *wails.ConversationSettingsService
	resolver  *project.Resolver
	id        string
	conv      string
	user      []ports.PermissionRule
	forgotten []ports.ConversationID
	settings  ports.ConversationSettingsStore
	ceiling   func() *policy.Policy
	tools     func() []string
}

func newProjectPermsFixture(t *testing.T) *projectPermsFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &projectPermsFixture{user: []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto}, {Pattern: "email.send", Level: ports.LevelConfirm}}}
	mem := memstore.New()
	hist, err := history.New(history.Deps{
		Persisted: db, Memory: mem, Mode: incognito.New(func() ports.Settings { return ports.Settings{} }),
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: ports.ClonePermissions(f.user)}
		},
		PersistedSettings: db, MemorySettings: mem,
	})
	if err != nil {
		t.Fatal(err)
	}
	ceiling := func() *policy.Policy { p, _ := policy.New(f.user); return p }
	tools := func() []string { return []string{"files.read", "files.write", "email.send"} }
	kinds := func() map[string][]string {
		return map[string][]string{"files.write": {"folders"}, "files.read": {}, "email.send": {}}
	}
	svc, err := project.New(project.Deps{
		Store: db, Settings: hist, Open: hist.OpenIn,
		DeleteConversation: func(ctx context.Context, id ports.ConversationID) error { _, err := hist.Delete(ctx, id); return err },
		Forget:             func(id ports.ConversationID) { f.forgotten = append(f.forgotten, id) },
		Ceiling:            ceiling,
		Tools:              tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.projects = wails.WithProjectPermissions(wails.NewProjectService(svc, hist, nil), wails.ProjectPermissionsDeps{
		Defaults:  func() []ports.PermissionRule { return f.user },
		Grantable: func(tool string) bool { return tool != "email.send" },
		Kinds:     kinds,
	})
	f.resolver = project.NewResolver(hist.Settings(), db)
	f.settings, f.ceiling, f.tools = hist.Settings(), ceiling, tools
	f.convs = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: hist.Settings(), Ceiling: ceiling, Tools: tools,
		Defaults: func() []ports.PermissionRule { return f.user },
		Kinds:    kinds, Projects: f.resolver,
	})
	p, err := f.projects.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	f.id = p.ID
	c, err := f.projects.CreateConversation(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.conv = c.ID
	return f
}

func toolOf(t *testing.T, tools []wails.ConversationToolView, name string) wails.ConversationToolView {
	t.Helper()
	i := slices.IndexFunc(tools, func(v wails.ConversationToolView) bool { return v.Tool == name })
	if i < 0 {
		t.Fatalf("no %s in %+v", name, tools)
	}
	return tools[i]
}

func TestProjectPermissionsSection(t *testing.T) {
	ctx := context.Background()
	f := newProjectPermsFixture(t)
	if err := f.projects.SetToolLevel(ctx, f.id, "email.send", "auto"); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("looser than the user's: %v", err)
	}
	if err := f.projects.SetToolLevel(ctx, f.id, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	tools, err := f.projects.Tools(ctx, f.id)
	if err != nil {
		t.Fatal(err)
	}
	if w := toolOf(t, tools, "files.write"); w.Level != "confirm" || w.DefaultLevel != "auto" || !w.Differs || !w.Grantable || w.Module != "files" {
		t.Fatalf("files.write %+v", w)
	}
	if e := toolOf(t, tools, "email.send"); e.Grantable || slices.Contains(e.Allowed, "auto") {
		t.Fatalf("email.send %+v", e)
	}
	folder := abs("home", "me", "Acme")
	if err := f.projects.SetToolConstraints(ctx, f.id, "files.write", &wails.ConstraintsView{Folders: []string{folder}}); err != nil {
		t.Fatal(err)
	}
	if err := f.projects.SetToolConstraints(ctx, f.id, "files.read", &wails.ConstraintsView{Folders: []string{folder}}); !errorHasCode(err, errcode.SettingsInvalidConstraint) {
		t.Fatalf("a kind the tool does not declare: %v", err)
	}
	tools, _ = f.projects.Tools(ctx, f.id)
	if w := toolOf(t, tools, "files.write"); w.Constraints == nil || !slices.Equal(w.Constraints.Folders, []string{folder}) {
		t.Fatalf("constraints %+v", w.Constraints)
	}
	if err := f.projects.SetPermissions(ctx, f.id, []wails.PermissionView{{Pattern: "files.read", Level: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.forgotten, ports.ConversationID(f.conv)) {
		t.Fatalf("its conversations forget their session approvals: %v", f.forgotten)
	}
	if _, err := f.projects.Tools(ctx, "nope"); err == nil {
		t.Fatal("unknown project")
	}
	if err := f.projects.SetPermissions(ctx, "nope", nil); err == nil {
		t.Fatal("unknown project")
	}
	if err := f.projects.SetToolConstraints(ctx, "nope", "files.write", nil); err == nil {
		t.Fatal("unknown project")
	}
}

func TestProjectContaminatedGrants(t *testing.T) {
	ctx := context.Background()
	f := newProjectPermsFixture(t)
	if err := f.projects.SetContaminatedGrants(ctx, f.id, []wails.GrantView{{Tool: "email.send"}}); !errorHasCode(err, errcode.SettingsInvalidGrant) {
		t.Fatalf("an ungrantable tool: %v", err)
	}
	if err := f.projects.SetContaminatedGrants(ctx, f.id, []wails.GrantView{{Tool: "files.*"}}); !errorHasCode(err, errcode.SettingsInvalidGrant) {
		t.Fatalf("an invalid grant: %v", err)
	}
	if err := f.projects.SetContaminatedGrants(ctx, f.id, []wails.GrantView{{Tool: "files.write"}}); err != nil {
		t.Fatal(err)
	}
	got, err := f.projects.ContaminatedGrants(ctx, f.id)
	if err != nil || len(got) != 1 || got[0].Tool != "files.write" {
		t.Fatalf("grants %+v, %v", got, err)
	}
	if _, err := f.projects.ContaminatedGrants(ctx, "nope"); err == nil {
		t.Fatal("unknown project")
	}
	if err := f.projects.SetContaminatedGrants(ctx, "nope", nil); err == nil {
		t.Fatal("unknown project")
	}
}

func TestAProjectConversationsSettingsSitUnderTheProject(t *testing.T) {
	ctx := context.Background()
	f := newProjectPermsFixture(t)
	if err := f.projects.SetToolLevel(ctx, f.id, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	if err := f.convs.SetToolLevel(ctx, f.conv, "files.write", "auto"); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("above the project: %v", err)
	}
	if err := f.convs.SetPermissions(ctx, f.conv, []wails.PermissionView{{Pattern: "files.*", Level: "auto"}}); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("above the project: %v", err)
	}
	tools, err := f.convs.Tools(ctx, f.conv)
	if err != nil {
		t.Fatal(err)
	}
	if w := toolOf(t, tools, "files.write"); w.DefaultLevel != "confirm" || slices.Contains(w.Allowed, "auto") {
		t.Fatalf("the default of a project conversation is the project's ceiling: %+v", w)
	}
	// Reset copies the user's rules, clamped under the project's.
	if err := f.convs.ResetPermissions(ctx, f.conv); err != nil {
		t.Fatal(err)
	}
	got, _ := f.convs.Get(ctx, f.conv)
	if slices.ContainsFunc(got.Permissions, func(v wails.PermissionView) bool { return v.Pattern == "files.*" }) {
		t.Fatalf("the rule above the project is not copied: %+v", got.Permissions)
	}
	if err := f.convs.SetToolConstraints(ctx, f.conv, "files.write", nil); err != nil {
		t.Fatal(err)
	}
}

// movingStore is the settings store of a conversation moved into another
// project just before each read-modify-write starts: what a move landing
// between a change's call and its save does.
type movingStore struct {
	ports.ConversationSettingsStore
	move func()
}

func (m *movingStore) UpdateConversationSettings(ctx context.Context, id ports.ConversationID,
	change func(*ports.ConversationSettings, bool) error,
) error {
	m.move()
	return m.ConversationSettingsStore.(ports.ConversationSettingsUpdater).UpdateConversationSettings(ctx, id, change)
}

// A change is checked against the ceiling of the project the settings name
// when they are saved: a move into a stricter project meanwhile refuses a
// rule the old project allowed.
func TestAChangeIsCheckedAgainstTheProjectItIsSavedIn(t *testing.T) {
	ctx := context.Background()
	f := newProjectPermsFixture(t)
	strict, err := f.projects.Create(ctx, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.projects.SetToolLevel(ctx, strict.ID, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	// Each change starts in Acme and is saved in Globex.
	store := &movingStore{ConversationSettingsStore: f.settings, move: func() {
		if _, err := f.projects.MoveConversation(ctx, f.conv, strict.ID); err != nil {
			t.Fatal(err)
		}
	}}
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: store, Ceiling: f.ceiling, Tools: f.tools,
		Defaults: func() []ports.PermissionRule { return f.user }, Projects: f.resolver,
	})
	changes := map[string]func() error{
		"level": func() error { return svc.SetToolLevel(ctx, f.conv, "files.write", "auto") },
		"set": func() error {
			return svc.SetPermissions(ctx, f.conv, []wails.PermissionView{{Pattern: "files.write", Level: "auto"}})
		},
	}
	for name, change := range changes {
		if _, err := f.projects.MoveConversation(ctx, f.conv, f.id); err != nil {
			t.Fatal(err)
		}
		if err := change(); !errorHasCode(err, errcode.SettingsAboveCeiling) {
			t.Errorf("%s, moved into the stricter project: %v", name, err)
		}
	}
}

func TestAProjectThatCannotBeReadRefusesTheConversationsChanges(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	if err := store.Save(ctx, ports.Conversation{ID: "c"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConversationSettings(ctx, "c", ports.ConversationSettings{Project: "p1"}); err != nil {
		t.Fatal(err)
	}
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store:    store,
		Ceiling:  func() *policy.Policy { return nil },
		Tools:    func() []string { return nil },
		Defaults: func() []ports.PermissionRule { return nil },
		Projects: brokenProjects{},
	})
	for name, err := range map[string]error{
		"set":         svc.SetPermissions(ctx, "c", nil),
		"reset":       svc.ResetPermissions(ctx, "c"),
		"level":       svc.SetToolLevel(ctx, "c", "files.read", "confirm"),
		"constraints": svc.SetToolConstraints(ctx, "c", "files.read", nil),
	} {
		if !errorHasCode(err, errcode.CommandProjectUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Tools(ctx, "c"); !errorHasCode(err, errcode.CommandProjectUnavailable) {
		t.Errorf("tools: %v", err)
	}
}

type brokenProjects struct{}

func (brokenProjects) ProjectOf(context.Context, ports.ConversationID) (ports.Project, bool, error) {
	return ports.Project{}, false, errors.New("disk")
}

func (brokenProjects) Project(context.Context, ports.ProjectID) (ports.Project, bool, error) {
	return ports.Project{}, false, errors.New("disk")
}

func errorHasCode(err error, code errcode.Code) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}
