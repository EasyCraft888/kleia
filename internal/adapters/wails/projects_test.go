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
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "kleia.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mem := memstore.New()
	hist, err := history.New(history.Deps{
		Persisted: db, Memory: mem, Mode: incognito.New(func() ports.Settings { return ports.Settings{} }),
		Defaults:          func() ports.ConversationSettings { return ports.ConversationSettings{} },
		PersistedSettings: db, MemorySettings: mem,
	})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := project.New(project.Deps{
		Store: db, Settings: hist, Open: hist.OpenIn,
		DeleteConversation: func(ctx context.Context, id ports.ConversationID) error { _, err := hist.Delete(ctx, id); return err },
		Ceiling:            func() *policy.Policy { return nil },
		Tools:              func() []string { return nil },
		Models:             models,
	})
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	return wails.NewProjectService(svc, hist, func(e string) { events = append(events, e) }), &events
}

func TestProjectServiceEventsAndViews(t *testing.T) {
	ctx := context.Background()
	s, events := newProjectService(t)
	p, err := s.Create(ctx, "Acme")
	if err != nil || p.Name != "Acme" || p.Folders == nil || p.CreatedAt == "" {
		t.Fatalf("create %+v, %v", p, err)
	}
	if got, err := s.Get(ctx, p.ID); err != nil || got.ID != p.ID {
		t.Fatalf("get %+v, %v", got, err)
	}
	c, err := s.CreateConversation(ctx, p.ID)
	if err != nil || c.Project != p.ID {
		t.Fatalf("conversation %+v, %v", c, err)
	}
	report, err := s.MoveConversation(ctx, c.ID, "")
	if err != nil || report.DroppedRules == nil || report.DroppedGrants == nil {
		t.Fatalf("move %+v, %v", report, err)
	}
	want := []string{wails.ProjectsChangedEvent, wails.ProjectsChangedEvent, wails.ConversationsChangedEvent,
		wails.ProjectsChangedEvent, wails.ConversationsChangedEvent}
	if !slices.Equal(*events, want) {
		t.Fatalf("events %v", *events)
	}
	if err := s.Delete(ctx, p.ID, ""); err != nil {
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
	s, events := newProjectServiceWith(t, failingModels{})
	p, err := s.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetModel(ctx, p.ID, "anthropic", "opus"); err != nil {
		t.Fatal(err)
	}
	other, err := s.Create(ctx, "Globex")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConversation(ctx, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := len(*events)
	report, err := s.MoveConversation(ctx, c.ID, p.ID)
	if err != nil || report.ModelChanged || report.ModelError != errcode.ModelFailed {
		t.Fatalf("move %+v, %v", report, err)
	}
	if len(*events) == before {
		t.Fatal("the move is told")
	}
}

func TestProjectServiceErrorsAreCoded(t *testing.T) {
	ctx := context.Background()
	s, _ := newProjectService(t)
	for name, err := range map[string]error{
		"get":           func() error { _, err := s.Get(ctx, "nope"); return err }(),
		"rename":        s.Rename(ctx, "nope", "x"),
		"archive":       s.SetArchived(ctx, "nope", true),
		"delete":        s.Delete(ctx, "nope", ""),
		"conversations": func() error { _, err := s.Conversations(ctx, "nope"); return err }(),
		"create in":     func() error { _, err := s.CreateConversation(ctx, "nope"); return err }(),
		"move into":     func() error { _, err := s.MoveConversation(ctx, "c1", "nope"); return err }(),
	} {
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.ProjectNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Create(ctx, ""); err == nil {
		t.Fatal("an empty name is refused")
	}
	p, err := s.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveConversation(ctx, "c1", p.ID); err == nil {
		t.Fatal("an unknown conversation is refused")
	} else if coded, _ := errcode.As(err); coded.Code != errcode.ConversationNotFound || coded.Params["id"] != "c1" {
		t.Fatalf("unknown conversation: %v", err)
	}
	if list, err := s.List(ctx); err != nil || len(list) != 1 {
		t.Fatalf("list %+v, %v", list, err)
	}
}
