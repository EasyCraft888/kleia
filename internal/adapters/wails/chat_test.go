package wails_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscript(t *testing.T) {
	at := time.Date(2026, 11, 21, 9, 18, 0, 0, time.UTC)
	msgs := []ports.Message{
		{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "List my tasks"}}, At: at},
		{Role: ports.RoleAssistant, Parts: []ports.Part{
			ports.TextPart{Text: "Looking."},
			ports.ToolCallPart{ID: "1", Name: "tasks.list", Args: json.RawMessage(`{}`)},
			ports.ToolCallPart{ID: "2", Name: "email.send", Args: json.RawMessage(`{}`)},
		}},
		{Role: ports.RoleTool, Parts: []ports.Part{
			ports.ToolResultPart{CallID: "1", Content: "4 tasks", Data: json.RawMessage(`[{"title":"a"}]`)},
			ports.ToolResultPart{CallID: "2", Content: "rejected : no", IsError: true},
		}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "You have 4 tasks."}}},
	}
	msgs[1].Usage = &ports.MessageUsage{InputTokens: 1240, OutputTokens: 380, Cost: 0.02, Priced: true}
	msgs[3].Usage = &ports.MessageUsage{InputTokens: 1500, OutputTokens: 60, Cost: 0.01, Priced: true}
	got := wails.Transcript(msgs)
	if len(got) != 2 || got[0].At != "2026-11-21T09:18:00Z" || got[1].Text != "Looking.\n\nYou have 4 tasks." {
		t.Fatalf("%+v", got)
	}
	if len(got[1].Usage) != 2 || got[1].Usage[0].InputTokens != 1240 || got[1].Usage[1].Cost != 0.01 {
		t.Errorf("usage %+v", got[1].Usage)
	}
	calls := got[1].ToolCalls
	if len(calls) != 2 || calls[0].Status != "success" || calls[0].Result != "4 tasks" || calls[1].Status != "rejected" ||
		string(calls[0].Data) != `[{"title":"a"}]` || calls[1].Data != nil {
		t.Errorf("%+v", calls)
	}
}
