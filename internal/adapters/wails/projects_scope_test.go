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
	s, events := newProjectService(t)
	p, err := s.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	*events = nil
	if err := s.SetScope(ctx, p.ID, ""); err != nil || !slices.Equal(*events, []string{wails.ProjectsChangedEvent}) {
		t.Fatalf("set: %v, events %v", err, *events)
	}
	// The service of the tests has no search settings: no scope to name.
	if c, ok := errcode.As(s.SetScope(ctx, p.ID, "apollo")); !ok || c.Code != errcode.KnowledgeScopeNotFound {
		t.Fatalf("unknown scope: %v", c)
	}
}

// scopeProjects is a ConversationProjects with one project per
// conversation.
type scopeProjects struct {
	of  map[ports.ConversationID]ports.Project
	err error
}

func (p scopeProjects) ProjectOf(_ context.Context, id ports.ConversationID) (ports.Project, bool, error) {
	pr, ok := p.of[id]
	return pr, ok, p.err
}

func (p scopeProjects) Project(_ context.Context, id ports.ProjectID) (ports.Project, bool, error) {
	for _, pr := range p.of {
		if pr.ID == id {
			return pr, true, p.err
		}
	}
	return ports.Project{}, false, p.err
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
	k := ports.KnowledgeSettings{DefaultScope: "default", Scopes: []ports.KnowledgeScope{{ID: "default"}, {ID: "apollo"}}}
	projects := &scopeProjects{of: map[ports.ConversationID]ports.Project{"in": {ID: "p1", Scope: "gone"}}}
	svc := wails.NewConversationSettingsService(wails.ConversationSettingsDeps{
		Store: store, Knowledge: func() ports.KnowledgeSettings { return k }, Projects: projects,
	})
	if v, err := svc.Get(ctx, "in"); err != nil || v.Scope != "gone" || !v.ScopeFromProject || !v.ScopeMissing {
		t.Fatalf("in a project: %+v, %v", v, err)
	}
	if c, ok := errcode.As(svc.SetScope(ctx, "in", "apollo")); !ok || c.Code != errcode.SettingsScopeSetByProject {
		t.Fatalf("choice in a project: %v", c)
	}
	if set, _, _ := store.ConversationSettings(ctx, "in"); set.Scope != "default" {
		t.Fatalf("the refused choice was saved: %+v", set)
	}
	if err := svc.SetScope(ctx, "out", "apollo"); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.Get(ctx, "out"); err != nil || v.Scope != "apollo" || v.ScopeFromProject {
		t.Fatalf("in no project: %+v, %v", v, err)
	}
	projects.err = errors.New("disk")
	if _, err := svc.Get(ctx, "in"); err == nil {
		t.Fatal("an unreadable project fails the view")
	} else if c, ok := errcode.As(err); !ok || c.Code != errcode.CommandProjectUnavailable {
		t.Fatalf("unreadable project: %v", err)
	}
}
