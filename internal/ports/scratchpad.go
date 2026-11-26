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

type scratchpadStoreKey struct{}

// WithScratchpadStore returns a context whose scratchpad tools use store
// instead of the conversation's: a sub-agent's own scratchpad (E37-1), in
// memory and gone with the call.
func WithScratchpadStore(ctx context.Context, store ScratchpadStore) context.Context {
	return context.WithValue(ctx, scratchpadStoreKey{}, store)
}

// ScratchpadStoreFrom returns the store set by WithScratchpadStore, false
// if none: the scratchpad tools then use the conversation's.
func ScratchpadStoreFrom(ctx context.Context) (ScratchpadStore, bool) {
	s, ok := ctx.Value(scratchpadStoreKey{}).(ScratchpadStore)
	return s, ok && s != nil
}
