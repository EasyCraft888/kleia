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

// projectPermissionsFixture is the project service and the conversation settings
// service over one kleia.db, the user's rules files.* auto and email.send
// confirm, and a project "Acme" holding the conversation.
type projectPermissionsFixture struct {
	projects      *wails.ProjectService
	conversations *wails.ConversationSettingsService
	resolver      *project.Resolver
	id            string
	conversation  string
	user          []ports.PermissionRule
	forgotten     []ports.ConversationID
	settings      ports.ConversationSettingsStore
	ceiling       func() *policy.Policy
	tools         func() []string
}

func newProjectPermissionsFixture(t *testing.T) *projectPermissionsFixture {
	t.Helper()
	ctx := context.Background()
	database, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	fixture := &projectPermissionsFixture{user: []ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto}, {Pattern: "email.send", Level: ports.LevelConfirm}}}
	memories := memstore.New()
	conversationHistory, err := history.New(history.Deps{
		Persisted: database, Memory: memories, Mode: incognito.New(func() ports.Settings { return ports.Settings{} }),
		Defaults: func() ports.ConversationSettings {
			return ports.ConversationSettings{Permissions: ports.ClonePermissions(fixture.user)}
		},
		PersistedSettings: database, MemorySettings: memories,
	})
	if err != nil {
		t.Fatal(err)
	}
	ceiling := func() *policy.Policy { toolPolicy, _ := policy.New(fixture.user); return toolPolicy }
	tools := func() []string { return []string{"files.read", "files.write", "email.send"} }
	kinds := func() map[string][]string {
		return map[string][]string{"files.write": {"folders"}, "files.read": {}, "email.send": {}}
	}
	projects, err := project.New(project.Deps{
		Store: database, Settings: conversationHistory, Open: conversationHistory.OpenIn,
		DeleteConversation: func(ctx context.Context, id ports.ConversationID) error {
			_, err := conversationHistory.Delete(ctx, id)
			return err
		},
		Forget:  func(id ports.ConversationID) { fixture.forgotten = append(fixture.forgotten, id) },
		Ceiling: ceiling,
		Tools:   tools,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.projects = wails.WithProjectPermissions(wails.NewProjectService(projects, conversationHistory, nil), wails.ProjectPermissionsDeps{
		Defaults:  func() []ports.PermissionRule { return fixture.user },
		Grantable: func(tool string) bool { return tool != "email.send" },
		Kinds:     kinds,
	})
	fixture.resolver = project.NewResolver(conversationHistory.Settings(), database)
	fixture.settings, fixture.ceiling, fixture.tools = conversationHistory.Settings(), ceiling, tools
	fixture.conversations = wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: conversationHistory.Settings(), Ceiling: ceiling, Tools: tools,
		Defaults: func() []ports.PermissionRule { return fixture.user },
		Kinds:    kinds, Projects: fixture.resolver,
	})
	created, err := fixture.projects.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	fixture.id = created.ID
	summary, err := fixture.projects.CreateConversation(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	fixture.conversation = summary.ID
	return fixture
}

func toolOf(t *testing.T, tools []wails.ConversationToolView, name string) wails.ConversationToolView {
	t.Helper()
	i := slices.IndexFunc(tools, func(view wails.ConversationToolView) bool { return view.Tool == name })
	if i < 0 {
		t.Fatalf("no %s in %+v", name, tools)
	}
	return tools[i]
}

func TestProjectPermissionsSection(t *testing.T) {
	ctx := context.Background()
	fixture := newProjectPermissionsFixture(t)
	if err := fixture.projects.SetToolLevel(ctx, fixture.id, "email.send", "auto"); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("looser than the user's: %v", err)
	}
	if err := fixture.projects.SetToolLevel(ctx, fixture.id, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	tools, err := fixture.projects.Tools(ctx, fixture.id)
	if err != nil {
		t.Fatal(err)
	}
	if tool := toolOf(t, tools, "files.write"); tool.Level != "confirm" || tool.DefaultLevel != "auto" || !tool.Differs || !tool.Grantable || tool.Module != "files" {
		t.Fatalf("files.write %+v", tool)
	}
	if tool := toolOf(t, tools, "email.send"); tool.Grantable || slices.Contains(tool.Allowed, "auto") {
		t.Fatalf("email.send %+v", tool)
	}
	folder := absolutePath("home", "me", "Acme")
	if err := fixture.projects.SetToolConstraints(ctx, fixture.id, "files.write", &wails.ConstraintsView{Folders: []string{folder}}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.projects.SetToolConstraints(ctx, fixture.id, "files.read", &wails.ConstraintsView{Folders: []string{folder}}); !errorHasCode(err, errcode.SettingsInvalidConstraint) {
		t.Fatalf("a kind the tool does not declare: %v", err)
	}
	tools, _ = fixture.projects.Tools(ctx, fixture.id)
	if tool := toolOf(t, tools, "files.write"); tool.Constraints == nil || !slices.Equal(tool.Constraints.Folders, []string{folder}) {
		t.Fatalf("constraints %+v", tool.Constraints)
	}
	if err := fixture.projects.SetPermissions(ctx, fixture.id, []wails.PermissionView{{Pattern: "files.read", Level: "forbidden"}}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(fixture.forgotten, ports.ConversationID(fixture.conversation)) {
		t.Fatalf("its conversations forget their session approvals: %v", fixture.forgotten)
	}
	if _, err := fixture.projects.Tools(ctx, "nope"); err == nil {
		t.Fatal("unknown project")
	}
	if err := fixture.projects.SetPermissions(ctx, "nope", nil); err == nil {
		t.Fatal("unknown project")
	}
	if err := fixture.projects.SetToolConstraints(ctx, "nope", "files.write", nil); err == nil {
		t.Fatal("unknown project")
	}
}

func TestProjectContaminatedGrants(t *testing.T) {
	ctx := context.Background()
	fixture := newProjectPermissionsFixture(t)
	if err := fixture.projects.SetContaminatedGrants(ctx, fixture.id, []wails.GrantView{{Tool: "email.send"}}); !errorHasCode(err, errcode.SettingsInvalidGrant) {
		t.Fatalf("an ungrantable tool: %v", err)
	}
	if err := fixture.projects.SetContaminatedGrants(ctx, fixture.id, []wails.GrantView{{Tool: "files.*"}}); !errorHasCode(err, errcode.SettingsInvalidGrant) {
		t.Fatalf("an invalid grant: %v", err)
	}
	if err := fixture.projects.SetContaminatedGrants(ctx, fixture.id, []wails.GrantView{{Tool: "files.write"}}); err != nil {
		t.Fatal(err)
	}
	got, err := fixture.projects.ContaminatedGrants(ctx, fixture.id)
	if err != nil || len(got) != 1 || got[0].Tool != "files.write" {
		t.Fatalf("grants %+v, %v", got, err)
	}
	if _, err := fixture.projects.ContaminatedGrants(ctx, "nope"); err == nil {
		t.Fatal("unknown project")
	}
	if err := fixture.projects.SetContaminatedGrants(ctx, "nope", nil); err == nil {
		t.Fatal("unknown project")
	}
}

func TestAProjectConversationsSettingsSitUnderTheProject(t *testing.T) {
	ctx := context.Background()
	fixture := newProjectPermissionsFixture(t)
	if err := fixture.projects.SetToolLevel(ctx, fixture.id, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	if err := fixture.conversations.SetToolLevel(ctx, fixture.conversation, "files.write", "auto"); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("above the project: %v", err)
	}
	if err := fixture.conversations.SetPermissions(ctx, fixture.conversation, []wails.PermissionView{{Pattern: "files.*", Level: "auto"}}); !errorHasCode(err, errcode.SettingsAboveCeiling) {
		t.Fatalf("above the project: %v", err)
	}
	tools, err := fixture.conversations.Tools(ctx, fixture.conversation)
	if err != nil {
		t.Fatal(err)
	}
	if tool := toolOf(t, tools, "files.write"); tool.DefaultLevel != "confirm" || slices.Contains(tool.Allowed, "auto") {
		t.Fatalf("the default of a project conversation is the project's ceiling: %+v", tool)
	}
	// Reset copies the user's rules, clamped under the project's.
	if err := fixture.conversations.ResetPermissions(ctx, fixture.conversation); err != nil {
		t.Fatal(err)
	}
	got, _ := fixture.conversations.Get(ctx, fixture.conversation)
	if slices.ContainsFunc(got.Permissions, func(view wails.PermissionView) bool { return view.Pattern == "files.*" }) {
		t.Fatalf("the rule above the project is not copied: %+v", got.Permissions)
	}
	if err := fixture.conversations.SetToolConstraints(ctx, fixture.conversation, "files.write", nil); err != nil {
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

func (fake *movingStore) UpdateConversationSettings(ctx context.Context, id ports.ConversationID,
	change func(*ports.ConversationSettings, bool) error,
) error {
	fake.move()
	return fake.ConversationSettingsStore.(ports.ConversationSettingsUpdater).UpdateConversationSettings(ctx, id, change)
}

// A change is checked against the ceiling of the project the settings name
// when they are saved: a move into a stricter project meanwhile refuses a
// rule the old project allowed.
func TestAChangeIsCheckedAgainstTheProjectItIsSavedIn(t *testing.T) {
	ctx := context.Background()
	fixture := newProjectPermissionsFixture(t)
	strict, err := fixture.projects.Create(ctx, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.projects.SetToolLevel(ctx, strict.ID, "files.write", "confirm"); err != nil {
		t.Fatal(err)
	}
	// Each change starts in Acme and is saved in Globex.
	store := &movingStore{ConversationSettingsStore: fixture.settings, move: func() {
		if _, err := fixture.projects.MoveConversation(ctx, fixture.conversation, strict.ID); err != nil {
			t.Fatal(err)
		}
	}}
	service := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: store, Ceiling: fixture.ceiling, Tools: fixture.tools,
		Defaults: func() []ports.PermissionRule { return fixture.user }, Projects: fixture.resolver,
	})
	changes := map[string]func() error{
		"level": func() error { return service.SetToolLevel(ctx, fixture.conversation, "files.write", "auto") },
		"set": func() error {
			return service.SetPermissions(ctx, fixture.conversation, []wails.PermissionView{{Pattern: "files.write", Level: "auto"}})
		},
	}
	for name, change := range changes {
		if _, err := fixture.projects.MoveConversation(ctx, fixture.conversation, fixture.id); err != nil {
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
	service := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store:    store,
		Ceiling:  func() *policy.Policy { return nil },
		Tools:    func() []string { return nil },
		Defaults: func() []ports.PermissionRule { return nil },
		Projects: brokenProjects{},
	})
	for name, err := range map[string]error{
		"set":         service.SetPermissions(ctx, "c", nil),
		"reset":       service.ResetPermissions(ctx, "c"),
		"level":       service.SetToolLevel(ctx, "c", "files.read", "confirm"),
		"constraints": service.SetToolConstraints(ctx, "c", "files.read", nil),
	} {
		if !errorHasCode(err, errcode.CommandProjectUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := service.Tools(ctx, "c"); !errorHasCode(err, errcode.CommandProjectUnavailable) {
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
