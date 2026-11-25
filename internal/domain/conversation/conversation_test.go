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
