package conversation_test

import (
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/ports"
)

// The late result of a call joins its usage and replaces its data, on the
// latest result of that call only.
func TestSetLateResult(t *testing.T) {
	first := ports.MessageUsage{Provider: "anthropic", Model: "claude", InputTokens: 1}
	late := ports.MessageUsage{Provider: "openai", Model: "gpt", InputTokens: 2}
	c := &ports.Conversation{Messages: []ports.Message{
		conversation.ToolMessage([]ports.ToolResultPart{{CallID: "other", Content: "x"}}),
		conversation.ToolMessage([]ports.ToolResultPart{
			{CallID: "d1", Content: "sub-agent r started", Data: json.RawMessage(`{"state":"running"}`), Usage: []ports.MessageUsage{first}},
		}),
	}}
	ok := conversation.SetLateResult(c, "d1", ports.LateResult{
		Usage: []ports.MessageUsage{late}, Data: json.RawMessage(`{"state":"done"}`),
	})
	if !ok {
		t.Fatal("the result was not found")
	}
	got := c.Messages[1].Parts[0].(ports.ToolResultPart)
	if string(got.Data) != `{"state":"done"}` || len(got.Usage) != 2 || got.Usage[0] != first || got.Usage[1] != late {
		t.Fatalf("result %+v", got)
	}
	if got.Content != "sub-agent r started" {
		t.Fatalf("content changed: %q", got.Content)
	}
	if other := c.Messages[0].Parts[0].(ports.ToolResultPart); other.Data != nil || other.Usage != nil {
		t.Fatalf("another result changed: %+v", other)
	}
}

// Without data, the result keeps its own; an unknown call changes nothing.
func TestSetLateResultKeepsDataAndReportsUnknownCalls(t *testing.T) {
	c := &ports.Conversation{Messages: []ports.Message{
		conversation.ToolMessage([]ports.ToolResultPart{{CallID: "d1", Data: json.RawMessage(`{"state":"running"}`)}}),
	}}
	if !conversation.SetLateResult(c, "d1", ports.LateResult{}) {
		t.Fatal("the result was not found")
	}
	if got := c.Messages[0].Parts[0].(ports.ToolResultPart); string(got.Data) != `{"state":"running"}` {
		t.Fatalf("data %s", got.Data)
	}
	if conversation.SetLateResult(c, "nope", ports.LateResult{Data: json.RawMessage(`{}`)}) {
		t.Fatal("an unknown call was found")
	}
}

// A failure marker is a message of its own, read back by FailureOf, left out
// of what the model reads and dropped only at the end of the history.
func TestFailureMarker(t *testing.T) {
	part := ports.TurnFailurePart{Code: "agent.turn_limit", Params: map[string]string{"max": "20"}}
	marker := conversation.FailureMessage(part)
	if marker.Role != ports.RoleAssistant || marker.Origin != ports.OriginModel {
		t.Fatalf("marker %+v", marker)
	}
	if got, ok := conversation.FailureOf(marker); !ok || got.Code != part.Code || got.Params["max"] != "20" {
		t.Fatalf("FailureOf(marker) = %+v, %v", got, ok)
	}
	question := conversation.UserMessage("hello")
	mixed := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "x"}, part}}
	for _, message := range []ports.Message{question, mixed, {Role: ports.RoleAssistant}} {
		if _, ok := conversation.FailureOf(message); ok {
			t.Errorf("FailureOf(%+v) is a marker", message)
		}
	}

	messages := []ports.Message{question, marker, question, marker}
	if kept := conversation.ForModel(messages); len(kept) != 2 || kept[0].Role != ports.RoleUser || kept[1].Role != ports.RoleUser {
		t.Fatalf("ForModel kept %+v", kept)
	}
	if len(messages) != 4 {
		t.Fatal("ForModel modified the history")
	}

	history := &ports.Conversation{Messages: messages}
	if !conversation.DropFailure(history) || len(history.Messages) != 3 {
		t.Fatalf("the last marker was not dropped: %d messages", len(history.Messages))
	}
	if conversation.DropFailure(history) || len(history.Messages) != 3 {
		t.Fatal("an older marker followed by a message was dropped")
	}
	if conversation.DropFailure(&ports.Conversation{}) {
		t.Fatal("an empty history dropped a marker")
	}
}

// A failure part inside another message is stripped too: no request carries
// one, and a message left without parts is dropped.
func TestForModelStripsFailureParts(t *testing.T) {
	failure := ports.TurnFailurePart{Code: "model.failed"}
	mixed := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Hi."}, failure}}
	twice := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{failure, failure}}
	messages := []ports.Message{conversation.UserMessage("hello"), mixed, twice}
	kept := conversation.ForModel(messages)
	if len(kept) != 2 || len(kept[1].Parts) != 1 || conversation.Text(kept[1]) != "Hi." {
		t.Fatalf("ForModel kept %+v", kept)
	}
	if len(mixed.Parts) != 2 || len(messages[1].Parts) != 2 {
		t.Fatal("ForModel modified the history")
	}
}

// Resumable: the last message the model reads waits for its answer.
func TestResumable(t *testing.T) {
	question := conversation.UserMessage("hello")
	answer := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "Hi."}}}
	results := conversation.ToolMessage([]ports.ToolResultPart{{CallID: "1"}})
	marker := conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"})
	cases := []struct {
		name     string
		messages []ports.Message
		want     bool
	}{
		{"empty", nil, false},
		{"a question", []ports.Message{question}, true},
		{"tool results", []ports.Message{question, results}, true},
		{"an answer", []ports.Message{question, answer}, false},
		{"an answer, then a marker", []ports.Message{question, answer, marker}, false},
		{"a question, then a marker", []ports.Message{question, marker}, true},
	}
	for _, test := range cases {
		if got := conversation.Resumable(ports.Conversation{Messages: test.messages}); got != test.want {
			t.Errorf("%s: Resumable = %v", test.name, got)
		}
	}
}
