package memstore

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Scratchpad returns the scratchpad of a conversation: an empty one if the
// conversation has none or is unknown.
func (s *Store) Scratchpad(_ context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.convs[id].scratchpad, nil
}

// SetScratchpad replaces the scratchpad of a held conversation, or
// ports.ErrConversationNotFound.
func (s *Store) SetScratchpad(_ context.Context, id ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.convs[id]
	if !ok {
		return ports.Scratchpad{}, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	e.scratchpad = ports.Scratchpad{Content: content, UpdatedAt: at}
	s.convs[id] = e
	return e.scratchpad, nil
}
