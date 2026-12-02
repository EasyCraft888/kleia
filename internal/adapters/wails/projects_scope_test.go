package wails_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestProjectServiceSetScope(t *testing.T) {
	ctx := context.Background()
	service, events := newProjectService(t)
	project, err := service.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	*events = nil
	if err := service.SetScope(ctx, project.ID, ""); err != nil || !slices.Equal(*events, []string{wails.ProjectsChangedEvent}) {
		t.Fatalf("set: %v, events %v", err, *events)
	}
	// The service of the tests has no search settings: no scope to name.
	if coded, ok := errcode.As(service.SetScope(ctx, project.ID, "apollo")); !ok || coded.Code != errcode.KnowledgeScopeNotFound {
		t.Fatalf("unknown scope: %v", coded)
	}
}

// scopeProjects is a ConversationProjects with one project per
// conversation.
type scopeProjects struct {
	projects map[ports.ConversationID]ports.Project
	err      error
}

func (fake scopeProjects) ProjectOf(_ context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	project, ok := fake.projects[id]
	return project, ok, fake.err
}

func (fake scopeProjects) Project(_ context.Context, id ports.ProjectID) (ports.Project, bool, error) {
	for _, project := range fake.projects {
		if project.ID == id {
			return project, true, fake.err
		}
	}
	return ports.Project{}, false, fake.err
}

// A project conversation shows its project's scope, read-only (E30-4).
func TestConversationSettingsScopeOfAProject(t *testing.T) {
	ctx := context.Background()
	store := memstore.New()
	for _, id := range []ports.ConversationID{"in", "out"} {
		if err := store.Save(ctx, ports.Conversation{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetConversationSettings(ctx, "in", ports.ConversationSettings{Project: "p1", Scope: "default"}); err != nil {
		t.Fatal(err)
	}
	knowledgeSettings := ports.KnowledgeSettings{DefaultScope: "default", Scopes: []ports.KnowledgeScope{{ID: "default"}, {ID: "apollo"}}}
	projects := &scopeProjects{projects: map[ports.ConversationID]ports.Project{"in": {ID: "p1", Scope: "gone"}}}
	service := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: store, Knowledge: func() ports.KnowledgeSettings { return knowledgeSettings }, Projects: projects,
	})
	if view, err := service.Get(ctx, "in"); err != nil || view.Scope != "gone" || !view.ScopeFromProject || !view.ScopeMissing {
		t.Fatalf("in a project: %+v, %v", view, err)
	}
	if coded, ok := errcode.As(service.SetScope(ctx, "in", "apollo")); !ok || coded.Code != errcode.SettingsScopeSetByProject {
		t.Fatalf("choice in a project: %v", coded)
	}
	if set, _, _ := store.ConversationSettings(ctx, "in"); set.Scope != "default" {
		t.Fatalf("the refused choice was saved: %+v", set)
	}
	if err := service.SetScope(ctx, "out", "apollo"); err != nil {
		t.Fatal(err)
	}
	if view, err := service.Get(ctx, "out"); err != nil || view.Scope != "apollo" || view.ScopeFromProject {
		t.Fatalf("in no project: %+v, %v", view, err)
	}
	projects.err = errors.New("disk")
	if _, err := service.Get(ctx, "in"); err == nil {
		t.Fatal("an unreadable project fails the view")
	} else if coded, ok := errcode.As(err); !ok || coded.Code != errcode.CommandProjectUnavailable {
		t.Fatalf("unreadable project: %v", err)
	}
}
