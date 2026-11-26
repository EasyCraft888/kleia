package session_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// convSettings is a conversation settings store holding one conversation's
// instructions.
type convSettings struct {
	instructions string
	err          error
	reads        int
}

func (s *convSettings) ConversationSettings(context.Context, ports.ConversationID) (ports.ConversationSettings, bool, error) {
	s.reads++
	return ports.ConversationSettings{Instructions: s.instructions}, true, s.err
}

func (s *convSettings) SetConversationSettings(_ context.Context, _ ports.ConversationID, set ports.ConversationSettings) error {
	s.instructions = set.Instructions
	return nil
}

// instructedManager returns a manager over conversation "c" whose model
// answers each message with "ok".
func instructedManager(t *testing.T, llm *llmtest.LLM, settings ports.ConversationSettingsStore, pads ports.ScratchpadStore) *session.Manager {
	t.Helper()
	m, err := session.New(session.Deps{
		Store:       &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}},
		Models:      models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		System:      "You are Kleia.",
		Scratchpads: pads,
		Settings:    settings,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// lastSystem sends one message and returns the system prompt of its request.
func lastSystem(t *testing.T, m *session.Manager, llm *llmtest.LLM) string {
	t.Helper()
	done, err := m.Start(context.Background(), "c", "go on")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	req, ok := llm.LastRequest()
	if !ok {
		t.Fatal("no request")
	}
	return req.System
}

func TestInstructionsAfterTheGlobalPromptAndTheScratchpad(t *testing.T) {
	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	llm := llmtest.New(llmtest.Text("ok"))
	m := instructedManager(t, llm, &convSettings{instructions: "  Answer in French.\n"},
		&pads{pad: ports.Scratchpad{Content: "notes", UpdatedAt: at}})
	got := lastSystem(t, m, llm)
	want := "You are Kleia.\n\n" + session.ScratchpadRecall(5, at) + "\n\n" +
		session.InstructionsHeading + "\nAnswer in French."
	if got != want {
		t.Fatalf("system = %q, want %q", got, want)
	}
}

func TestNoInstructionsLeaveThePromptUnchanged(t *testing.T) {
	for name, store := range map[string]ports.ConversationSettingsStore{
		"none":       nil,
		"empty":      &convSettings{},
		"blank":      &convSettings{instructions: " \n\t"},
		"unreadable": &convSettings{instructions: "Answer in French.", err: errors.New("disk")},
	} {
		llm := llmtest.New(llmtest.Text("ok"))
		if got := lastSystem(t, instructedManager(t, llm, store, nil), llm); got != "You are Kleia." {
			t.Errorf("%s: system = %q", name, got)
		}
	}
}

func TestChangedInstructionsApplyFromTheNextMessage(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"), llmtest.Text("ok"))
	store := &convSettings{instructions: "Answer in French."}
	m := instructedManager(t, llm, store, nil)
	if got := lastSystem(t, m, llm); got != "You are Kleia.\n\n"+session.InstructionsHeading+"\nAnswer in French." {
		t.Fatalf("first system = %q", got)
	}
	store.instructions = "Answer in English."
	if got := lastSystem(t, m, llm); got != "You are Kleia.\n\n"+session.InstructionsHeading+"\nAnswer in English." {
		t.Fatalf("second system = %q", got)
	}
	if store.reads != 2 {
		t.Fatalf("%d reads, want one per message", store.reads)
	}
}
