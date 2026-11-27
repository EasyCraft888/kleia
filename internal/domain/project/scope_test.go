package project_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// A project names an existing scope, or none; nothing else (E30-4).
func TestSetScope(t *testing.T) {
	ctx := context.Background()
	set := &settings{m: map[ports.ConversationID]ports.ConversationSettings{}}
	st := &store{projects: map[ports.ProjectID]ports.Project{}, settings: set}
	k := ports.KnowledgeSettings{DefaultScope: "default", Scopes: []ports.KnowledgeScope{{ID: "default"}, {ID: "apollo"}}}
	svc, err := project.New(project.Deps{
		Store: st, Settings: set,
		Open: func(context.Context, func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
			return "", nil
		},
		DeleteConversation: func(context.Context, ports.ConversationID) error { return nil },
		Ceiling:            func() *policy.Policy { return nil },
		Tools:              func() []string { return nil },
		Knowledge:          func() ports.KnowledgeSettings { return k },
	})
	if err != nil {
		t.Fatal(err)
	}
	acme, err := svc.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := svc.SetScope(ctx, acme.ID, " apollo "); err != nil || p.Scope != "apollo" {
		t.Fatalf("set %+v, %v", p, err)
	}
	if _, err := svc.SetScope(ctx, acme.ID, "nowhere"); code(err) != errcode.KnowledgeScopeNotFound {
		t.Fatalf("unknown scope: %v", err)
	}
	if p, err := svc.SetScope(ctx, acme.ID, ""); err != nil || p.Scope != "" {
		t.Fatalf("back to the default: %+v, %v", p, err)
	}
	if _, err := svc.SetScope(ctx, "nope", ""); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
	// Without search settings, no scope can be named.
	f := newFixture(t)
	other, _ := f.svc.Create(ctx, "Globex")
	if _, err := f.svc.SetScope(ctx, other.ID, "apollo"); code(err) != errcode.KnowledgeScopeNotFound {
		t.Fatalf("no search settings: %v", err)
	}
}
