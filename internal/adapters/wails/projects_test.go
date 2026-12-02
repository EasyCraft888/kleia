package wails_test

import (
	"context"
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

func newProjectService(t *testing.T) (*wails.ProjectService, *[]string) {
	t.Helper()
	return newProjectServiceWith(t, nil)
}

// newProjectServiceWith is newProjectService with the conversations'
// models switched by models (nil: none).
func newProjectServiceWith(t *testing.T, models project.Models) (*wails.ProjectService, *[]string) {
	t.Helper()
	ctx := context.Background()
	database, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	memories := memstore.New()
	conversationHistory, err := history.New(history.Deps{
		Persisted: database, Memory: memories, Mode: incognito.New(func() ports.Settings { return ports.Settings{} }),
		Defaults:          func() ports.ConversationSettings { return ports.ConversationSettings{} },
		PersistedSettings: database, MemorySettings: memories,
	})
	if err != nil {
		t.Fatal(err)
	}
	projects, err := project.New(project.Deps{
		Store: database, Settings: conversationHistory, Open: conversationHistory.OpenIn,
		DeleteConversation: func(ctx context.Context, id ports.ConversationID) error {
			_, err := conversationHistory.Delete(ctx, id)
			return err
		},
		Ceiling: func() *policy.Policy { return nil },
		Tools:   func() []string { return nil },
		Models:  models,
	})
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	return wails.NewProjectService(projects, conversationHistory, func(event string) { events = append(events, event) }), &events
}

func TestProjectServiceEventsAndViews(t *testing.T) {
	ctx := context.Background()
	service, events := newProjectService(t)
	created, err := service.Create(ctx, "Acme")
	if err != nil || created.Name != "Acme" || created.Folders == nil || created.CreatedAt == "" {
		t.Fatalf("create %+v, %v", created, err)
	}
	if got, err := service.Get(ctx, created.ID); err != nil || got.ID != created.ID {
		t.Fatalf("get %+v, %v", got, err)
	}
	summary, err := service.CreateConversation(ctx, created.ID)
	if err != nil || summary.Project != created.ID {
		t.Fatalf("conversation %+v, %v", summary, err)
	}
	report, err := service.MoveConversation(ctx, summary.ID, "")
	if err != nil || report.DroppedRules == nil || report.DroppedGrants == nil {
		t.Fatalf("move %+v, %v", report, err)
	}
	want := []string{wails.ProjectsChangedEvent, wails.ProjectsChangedEvent, wails.ConversationsChangedEvent,
		wails.ProjectsChangedEvent, wails.ConversationsChangedEvent}
	if !slices.Equal(*events, want) {
		t.Fatalf("events %v", *events)
	}
	if err := service.Delete(ctx, created.ID, ""); err != nil {
		t.Fatalf("delete empty: %v", err)
	}
}

// failingModels offers every model and fails each switch.
type failingModels struct{}

func (failingModels) Offered(string, string) bool { return true }
func (failingModels) Usable(string, string) bool  { return true }
func (failingModels) Switch(context.Context, ports.ConversationID, string, string) (bool, error) {
	return false, errcode.New(errcode.ModelFailed)
}

// A model that cannot be switched does not fail the move: its code is in
// the report and the change is told.
func TestProjectServiceMoveReportsAFailedModelSwitch(t *testing.T) {
	ctx := context.Background()
	service, events := newProjectServiceWith(t, failingModels{})
	created, err := service.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetModel(ctx, created.ID, "anthropic", "opus"); err != nil {
		t.Fatal(err)
	}
	other, err := service.Create(ctx, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := service.CreateConversation(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := len(*events)
	report, err := service.MoveConversation(ctx, summary.ID, created.ID)
	if err != nil || report.ModelChanged || report.ModelError != errcode.ModelFailed {
		t.Fatalf("move %+v, %v", report, err)
	}
	if len(*events) == before {
		t.Fatal("the move is told")
	}
}

func TestProjectServiceErrorsAreCoded(t *testing.T) {
	ctx := context.Background()
	service, _ := newProjectService(t)
	for name, err := range map[string]error{
		"get":           func() error { _, err := service.Get(ctx, "nope"); return err }(),
		"rename":        service.Rename(ctx, "nope", "x"),
		"archive":       service.SetArchived(ctx, "nope", true),
		"delete":        service.Delete(ctx, "nope", ""),
		"conversations": func() error { _, err := service.Conversations(ctx, "nope"); return err }(),
		"create in":     func() error { _, err := service.CreateConversation(ctx, "nope"); return err }(),
		"move into":     func() error { _, err := service.MoveConversation(ctx, "c1", "nope"); return err }(),
	} {
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ProjectNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := service.Create(ctx, ""); err == nil {
		t.Fatal("an empty name is refused")
	}
	created, err := service.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.MoveConversation(ctx, "c1", created.ID); err == nil {
		t.Fatal("an unknown conversation is refused")
	} else if coded, _ := errcode.As(err); coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "c1" {
		t.Fatalf("unknown conversation: %v", err)
	}
	if list, err := service.List(ctx); err != nil || len(list) != 1 {
		t.Fatalf("list %+v, %v", list, err)
	}
}
