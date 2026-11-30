package memstore

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ConversationSettingsStore = (*Store)(nil)

// ConversationSettings returns the settings of a conversation; found false
// if it has none or is unknown.
func (store *Store) ConversationSettings(_ context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry := store.conversations[id]
	if entry.settings == nil {
		return ports.ConversationSettings{}, false, nil
	}
	return entry.settings.Clone(), true, nil
}

// SetConversationSettings replaces the settings of a held conversation, or
// ports.ErrConversationNotFound.
func (store *Store) SetConversationSettings(_ context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	settings := set.Clone()
	entry.settings = &settings
	store.conversations[id] = entry
	return nil
}
