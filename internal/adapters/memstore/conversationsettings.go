package memstore

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ConversationSettingsStore = (*Store)(nil)

// ConversationSettings returns the settings of a conversation; found false
// if it has none or is unknown.
func (s *Store) ConversationSettings(_ context.Context, id ports.ConversationID) (ports.ConversationSettings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.convs[id]
	if e.settings == nil {
		return ports.ConversationSettings{}, false, nil
	}
	return e.settings.Clone(), true, nil
}

// SetConversationSettings replaces the settings of a held conversation, or
// ports.ErrConversationNotFound.
func (s *Store) SetConversationSettings(_ context.Context, id ports.ConversationID, set ports.ConversationSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.convs[id]
	if !ok {
		return fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	c := set.Clone()
	e.settings = &c
	s.convs[id] = e
	return nil
}
