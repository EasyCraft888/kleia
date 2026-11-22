package ports

import (
	"context"
	"encoding/json"
	"time"
)

// ToolRunHistory reads the past runs of a tool across the saved
// conversations (E9-5): derived on read from the messages, nothing else is
// stored.
type ToolRunHistory interface {
	// ToolRuns returns at most limit successful runs of the tool, those
	// whose result carries view data (ADR 0011), the most recent result
	// first; the runs without a time come last.
	ToolRuns(ctx context.Context, tool string, limit int) ([]ToolRun, error)
}

// ToolRun is a successful tool call of a saved conversation.
type ToolRun struct {
	ConversationID    ConversationID
	ConversationTitle string
	CallID            string
	Args              json.RawMessage
	// Data is the view data of the result (ToolResultPart.Data).
	Data json.RawMessage
	// At is when the result was saved; zero for the messages saved before
	// message times were kept.
	At time.Time
}
