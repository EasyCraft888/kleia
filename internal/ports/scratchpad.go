package ports

import (
	"context"
	"time"
)

// ScratchpadStore keeps the scratchpad of each conversation (ADR 0052): one
// Markdown document the model writes to keep its working state. It lives
// with the conversation and goes with it; it is neither a note nor a file,
// and no search (conversations, memory, knowledge) reads it.
type ScratchpadStore interface {
	// Scratchpad returns the conversation's scratchpad: an empty one (zero
	// UpdatedAt) if nothing was ever written.
	Scratchpad(ctx context.Context, id ConversationID) (Scratchpad, error)
	// SetScratchpad replaces the conversation's scratchpad and returns it.
	// ErrConversationNotFound if the conversation does not exist.
	SetScratchpad(ctx context.Context, id ConversationID, content string, at time.Time) (Scratchpad, error)
}

// Scratchpad is the working document of a conversation.
type Scratchpad struct {
	Content   string // Markdown
	UpdatedAt time.Time
}
