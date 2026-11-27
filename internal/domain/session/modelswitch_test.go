package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// convProjects is a ConversationProjects giving every conversation one
// project.
type convProjects struct {
	p     ports.Project
	found bool
	err   error
}

func (c convProjects) ProjectOf(context.Context, ports.ConversationID) (ports.Project, bool, error) {
	return c.p, c.found, c.err
}

func projectManager(t *testing.T, llm *llmtest.LLM, store *memStore, projects ports.ConversationProjects) *session.Manager {
	t.Helper()
	m, err := session.New(session.Deps{
		Store:    store,
		Models:   models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		System:   "You are Kleia.",
		Settings: &convSettings{instructions: "Answer in French."},
		Projects: projects,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The project's instructions come between the global prompt and the
// conversation's own (ADR 0082).
func TestProjectInstructionsBeforeTheConversations(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"))
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	m := projectManager(t, llm, store, convProjects{p: ports.Project{Name: "Acme", Instructions: " Write for Acme.\n"}, found: true})
	got := lastSystem(t, m, llm)
	want := "You are Kleia.\n\n" + session.ProjectInstructionsHeading + "\nWrite for Acme.\n\n" +
		session.InstructionsHeading + "\nAnswer in French."
	if got != want {
		t.Fatalf("system = %q, want %q", got, want)
	}
}

// No project, blank instructions or a failed lookup add nothing.
func TestNoProjectInstructions(t *testing.T) {
	want := "You are Kleia.\n\n" + session.InstructionsHeading + "\nAnswer in French."
	for name, projects := range map[string]ports.ConversationProjects{
		"no projects": nil,
		"no project":  convProjects{},
		"blank":       convProjects{p: ports.Project{Instructions: "  "}, found: true},
		"failed":      convProjects{p: ports.Project{Instructions: "x"}, found: true, err: errors.New("disk")},
	} {
		llm := llmtest.New(llmtest.Text("ok"))
		store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
		if got := lastSystem(t, projectManager(t, llm, store, projects), llm); got != want {
			t.Errorf("%s: system = %q, want %q", name, got, want)
		}
	}
}

func TestModelSwitch(t *testing.T) {
	ctx := context.Background()
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{
		"new":   {ID: "new"},
		"local": {ID: "local", Provider: "lmstudio", Model: "qwen3-32b"},
	}}
	sw := session.NewModelSwitch(projectManager(t, llmtest.New(), store, nil))
	if !sw.Offered("lmstudio", "qwen3-32b") || sw.Offered("anthropic", "gone") {
		t.Fatal("offered: the settings' models only")
	}
	if !sw.Usable("anthropic", "claude-sonnet-5-5") || sw.Usable("anthropic", "gone") {
		t.Fatal("usable: offered or the default")
	}
	// A new conversation already runs on the default: stored, not a change.
	if changed, err := sw.Switch(ctx, "new", "anthropic", "claude-sonnet-5-5"); err != nil || changed {
		t.Fatalf("default: %t, %v", changed, err)
	}
	if c := store.convs["new"]; c.Model != "claude-sonnet-5-5" {
		t.Fatalf("stored %+v", c)
	}
	if changed, err := sw.Switch(ctx, "new", "anthropic", "claude-sonnet-5-5"); err != nil || changed {
		t.Fatalf("same model: %t, %v", changed, err)
	}
	if changed, err := sw.Switch(ctx, "local", "anthropic", "claude-sonnet-5-5"); err != nil || !changed {
		t.Fatalf("switch: %t, %v", changed, err)
	}
	if _, err := sw.Switch(ctx, "local", "anthropic", "gone"); err == nil {
		t.Fatal("a model not offered is refused")
	}
	if _, err := sw.Switch(ctx, "missing", "anthropic", "claude-sonnet-5-5"); err == nil {
		t.Fatal("an unknown conversation fails")
	}
}
