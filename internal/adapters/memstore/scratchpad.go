package memstore

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Scratchpad returns the scratchpad of a conversation: an empty one if the
// conversation has none or is unknown.
func (store *Store) Scratchpad(_ context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.conversations[id].scratchpad, nil
}

// SetScratchpad replaces the scratchpad of a held conversation, or
// ports.ErrConversationNotFound.
func (store *Store) SetScratchpad(_ context.Context, id ports.ConversationID, content string, updatedAt time.Time) (ports.Scratchpad, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return ports.Scratchpad{}, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	entry.scratchpad = ports.Scratchpad{Content: content, UpdatedAt: updatedAt}
	store.conversations[id] = entry
	return entry.scratchpad, nil
}
