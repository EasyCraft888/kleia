package session_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type pads struct {
	pad ports.Scratchpad
	err error
}

func (p *pads) Scratchpad(context.Context, ports.ConversationID) (ports.Scratchpad, error) {
	return p.pad, p.err
}

func (p *pads) SetScratchpad(context.Context, ports.ConversationID, string, time.Time) (ports.Scratchpad, error) {
	return p.pad, p.err
}

// systemOf sends one message and returns the system prompt the model got.
func systemOf(t *testing.T, store ports.ScratchpadStore) string {
	t.Helper()
	llm := llmtest.New(llmtest.Text("ok"))
	m, err := session.New(session.Deps{
		Store:       &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}},
		Models:      models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		System:      "You are Kleia.",
		Scratchpads: store,
	})
	if err != nil {
		t.Fatal(err)
	}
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

func TestScratchpadRecalledInTheSystemPrompt(t *testing.T) {
	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	got := systemOf(t, &pads{pad: ports.Scratchpad{Content: "3/10 emails done", UpdatedAt: at}})
	want := "You are Kleia.\n\n" + session.ScratchpadRecall(16, at)
	if got != want {
		t.Fatalf("system = %q, want %q", got, want)
	}
	if strings.Contains(got, "emails done") {
		t.Fatal("the content itself is in the prompt")
	}
}

func TestNoRecallWithoutScratchpad(t *testing.T) {
	for name, store := range map[string]ports.ScratchpadStore{
		"none":       nil,
		"empty":      &pads{},
		"unreadable": &pads{pad: ports.Scratchpad{Content: "x"}, err: errors.New("disk")},
	} {
		if got := systemOf(t, store); got != "You are Kleia." {
			t.Errorf("%s: system = %q", name, got)
		}
	}
}
