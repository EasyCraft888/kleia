package wails_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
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
	got := wails.Transcript(messages, nil)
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

// An answer shows its texts and its calls in the order they happened, each
// call read as an action by the tools' activities (F1-8).
func TestTranscriptKeepsTheOrderOfAnAnswer(t *testing.T) {
	messages := []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "Send it"}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{
			ports.TextPart{Text: "Let me "}, ports.TextPart{Text: "look."},
			ports.ToolCallPart{ID: "1", Name: "github.search", Args: json.RawMessage(`{"query":"Q3"}`)},
		}},
		{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{CallID: "1", Content: "found"}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{
			ports.TextPart{Text: "Sending."},
			ports.ToolCallPart{ID: "2", Name: "email.send", Args: json.RawMessage(`{"subject":"Q3 quote"}`)},
		}},
		{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{CallID: "2", Content: "sent"}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Done."}}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Anything else?"}}},
	}
	describe := func(name string, arguments json.RawMessage) (string, bool) {
		if name != "email.send" {
			return "", false
		}
		var values struct{ Subject string }
		if err := json.Unmarshal(arguments, &values); err != nil {
			t.Fatal(err)
		}
		return values.Subject, true
	}
	got := wails.Transcript(messages, describe)
	if len(got) != 2 || len(got[0].Parts) != 0 {
		t.Fatalf("%+v", got)
	}
	want := []wails.ChatPart{
		{Kind: "text", Text: "Let me look."}, {Kind: "tool", CallID: "1"}, {Kind: "text", Text: "Sending."},
		{Kind: "tool", CallID: "2"}, {Kind: "text", Text: "Done.\n\nAnything else?"},
	}
	if !reflect.DeepEqual(got[1].Parts, want) {
		t.Errorf("parts = %+v, want %+v", got[1].Parts, want)
	}
	calls := got[1].ToolCalls
	if len(calls) != 2 || calls[0].Known || calls[0].Object != "" || !calls[1].Known || calls[1].Object != "Q3 quote" {
		t.Errorf("calls = %+v", calls)
	}
	if plain := wails.Transcript(messages, nil); plain[1].ToolCalls[1].Known || plain[1].ToolCalls[1].Object != "" {
		t.Errorf("without activities, the call reads as %+v", plain[1].ToolCalls[1])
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
	got := wails.Transcript(messages, nil)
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
	got := wails.Transcript([]ports.Message{question, marker, question, answer, marker}, nil)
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

// Each turn carries the stored position of the message that opened it: the
// model calls and tool results folded into an answer leave gaps (ADR 0090).
func TestTranscriptCarriesTheStoredPosition(t *testing.T) {
	question := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "List my files"}}}
	call := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{ID: "1", Name: "files.list", Args: json.RawMessage(`{}`)}}}
	result := ports.Message{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{CallID: "1", Content: "a.md"}}}
	answer := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "One file."}}}
	got := wails.Transcript([]ports.Message{question, call, result, answer, question, answer}, nil)
	want := []int{0, 1, 4, 5}
	if len(got) != len(want) {
		t.Fatalf("%d turns, want %d", len(got), len(want))
	}
	for i, index := range want {
		if got[i].Index != index {
			t.Errorf("turn %d: index %d, want %d", i, got[i].Index, index)
		}
	}
}

// A turn is forkable when it is an answer ending on a final text: the model
// calls and tool results folded into it count, a user message, a turn
// stopped on a tool call or a failed one do not (ADR 0091).
func TestTranscriptMarksTheForkableAnswers(t *testing.T) {
	question := ports.Message{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "List my files"}}}
	call := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.ToolCallPart{ID: "1", Name: "files.list", Args: json.RawMessage(`{}`)}}}
	result := ports.Message{Role: ports.RoleTool, Parts: []ports.Part{ports.ToolResultPart{CallID: "1", Content: "a.md"}}}
	answer := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "One file."}}}
	marker := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TurnFailurePart{Code: "provider.unavailable"}}}
	got := wails.Transcript([]ports.Message{question, call, result, answer, question, call, result, question, marker}, nil)
	want := []bool{false, true, false, false, false, false}
	if len(got) != len(want) {
		t.Fatalf("%d turns, want %d", len(got), len(want))
	}
	for i, forkable := range want {
		if got[i].Forkable != forkable {
			t.Errorf("turn %d (%s %q): forkable %v, want %v", i, got[i].Role, got[i].Text, got[i].Forkable, forkable)
		}
	}
}

// Edit refuses, with their codes, a position that names no message the user
// wrote and an unknown conversation; nothing is saved.
func TestEditRefusals(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	stored := ports.Conversation{ID: "c", Messages: []ports.Message{
		{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Hello"}}},
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Hello."}}},
	}}
	if err := store.Save(ctx, stored); err != nil {
		t.Fatal(err)
	}
	sessions, err := session.New(session.Deps{Store: store, Models: staticModels{}})
	if err != nil {
		t.Fatal(err)
	}
	service := wails.NewChatService(sessions, store, nil, nil, nil)
	for _, test := range []struct {
		id    string
		index int
		text  string
		code  errcode.Code
	}{
		{id: "c", index: 1, text: "Goodbye.", code: errcode.CommandInvalidArguments},
		{id: "c", index: 0, text: " ", code: errcode.CommandInvalidArguments},
		{id: "missing", index: 0, text: "Hi", code: errcode.ConversationNotFound},
	} {
		err := service.Edit(ctx, test.id, test.index, test.text)
		if coded := wails.Classify(err); coded == nil || coded.Code != test.code {
			t.Errorf("Edit(%s, %d, %q) = %v, want %s", test.id, test.index, test.text, err, test.code)
		}
	}
	opened, err := service.Open(ctx, "c")
	if err != nil || len(opened.Messages) != 2 || opened.Messages[1].Text != "Hello." || opened.Running {
		t.Errorf("reopened %+v, %v", opened, err)
	}
}
