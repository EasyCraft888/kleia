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
			ports.ToolResultPart{CallID: "1", Content: "4 tasks"},
			ports.ToolResultPart{CallID: "2", Content: "rejected : no", IsError: true},
		}},
		{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TextPart{Text: "You have 4 tasks."}}},
	}
	got := wails.Transcript(msgs)
	if len(got) != 3 || got[0].At != "2026-11-21T09:18:00Z" || got[1].Text != "Looking." || got[2].Text != "You have 4 tasks." {
		t.Fatalf("%+v", got)
	}
	calls := got[1].ToolCalls
	if len(calls) != 2 || calls[0].Status != "success" || calls[0].Result != "4 tasks" || calls[1].Status != "rejected" {
		t.Errorf("%+v", calls)
	}
}
