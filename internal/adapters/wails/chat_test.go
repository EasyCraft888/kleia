package wails_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscript(t *testing.T) {
	date := time.Date(2026, 11, 21, 9, 18, 0, 0, time.UTC)
	messages := []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "List my tasks"}}, At: date},
		{Role: ports.RoleAssistant, Parts: []ports.Part{
			ports.TextPart{Text: "Looking."},
			ports.ToolCallPart{ID: "1", Name: "tasks.list", Args: json.RawMessage(`{}`)},
			ports.ToolCallPart{ID: "2", Name: "email.send", Args: json.RawMessage(`{}`)},
		}},
		{Role: ports.RoleTool, Parts: []ports.Part{
			ports.ToolResultPart{CallID: "1", Content: "4 tasks", Data: json.RawMessage(`{"tasks":4}`)},
			ports.ToolResultPart{CallID: "2", Content: "rejected : no", IsError: true},
		}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "You have 4 tasks."}}},
	}
	messages[1].Usage = &ports.MessageUsage{InputTokens: 1240, OutputTokens: 380, Cost: 0.02, Priced: true}
	messages[3].Usage = &ports.MessageUsage{InputTokens: 1500, OutputTokens: 60, Cost: 0.01, Priced: true}
	got := wails.Transcript(messages)
	if len(got) != 2 || got[0].At != "2026-11-21T09:18:00Z" || got[1].Text != "Looking.\n\nYou have 4 tasks." {
		t.Fatalf("%+v", got)
	}
	if len(got[1].Usage) != 2 || got[1].Usage[0].InputTokens != 1240 || got[1].Usage[1].Cost != 0.01 {
		t.Errorf("usage %+v", got[1].Usage)
	}
	calls := got[1].ToolCalls
	if len(calls) != 2 || calls[0].Status != "success" || calls[0].Result != "4 tasks" || string(calls[0].Data) != `{"tasks":4}` ||
		calls[1].Status != "rejected" || calls[1].Data != nil {
		t.Errorf("%+v", calls)
	}
}

// The model calls of a delegation's sub-agent join the answer's usage, in
// order, tagged with the delegate call (ADR 0060).
func TestTranscriptCarriesToolUsage(t *testing.T) {
	messages := []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "Compare"}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{ID: "d1", Name: "core.delegate", Args: json.RawMessage(`{}`)}},
			Usage: &ports.MessageUsage{Provider: "anthropic", Model: "claude", InputTokens: 100, Priced: true}},
		{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{CallID: "d1", Content: "Done.", Usage: []ports.MessageUsage{
			{Provider: "openai", Model: "gpt", InputTokens: 10, Cost: 1, Priced: true},
			{Provider: "openai", Model: "gpt", InputTokens: 20, Cost: 2, Priced: true},
		}}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Here."}},
			Usage: &ports.MessageUsage{Provider: "anthropic", Model: "claude", InputTokens: 200, Priced: true}},
	}
	got := wails.Transcript(messages)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	want := []wails.CallUsage{
		{InputTokens: 100, Priced: true, Provider: "anthropic", Model: "claude"},
		{InputTokens: 10, Cost: 1, Priced: true, Provider: "openai", Model: "gpt", CallID: "d1"},
		{InputTokens: 20, Cost: 2, Priced: true, Provider: "openai", Model: "gpt", CallID: "d1"},
		{InputTokens: 200, Priced: true, Provider: "anthropic", Model: "claude"},
	}
	if len(got[1].Usage) != len(want) {
		t.Fatalf("usage %+v", got[1].Usage)
	}
	for i := range want {
		if got[1].Usage[i] != want[i] {
			t.Errorf("call %d: %+v, want %+v", i+1, got[1].Usage[i], want[i])
		}
	}
}

// A failure marker shows on the assistant turn it ends, or on an empty one
// right after the user's message (ADR 0089).
func TestTranscriptCarriesTheFailure(t *testing.T) {
	marker := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TurnFailurePart{Code: "agent.turn_limit", Params: map[string]string{"max": "20"}}}}
	question := ports.Message{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "Tidy up"}}}
	answer := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Looking."}}}
	got := wails.Transcript([]ports.Message{question, marker, question, answer, marker})
	if len(got) != 4 {
		t.Fatalf("%d turns, want 4", len(got))
	}
	for _, index := range []int{1, 3} {
		failure := got[index].Failure
		if got[index].Role != "assistant" || failure == nil || failure.Code != "agent.turn_limit" || failure.Params["max"] != "20" {
			t.Errorf("turn %d: %+v", index, got[index])
		}
	}
	if got[1].Text != "" || got[3].Text != "Looking." {
		t.Errorf("texts %q, %q", got[1].Text, got[3].Text)
	}
}
