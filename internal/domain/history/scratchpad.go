package history

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Scratchpads returns the scratchpad store that follows the conversations
// (ADR 0052): the scratchpad of an incognito conversation stays in memory
// with it, never on disk; a discarded one has none.
func (h *History) Scratchpads(persisted, memory ports.ScratchpadStore) ports.ScratchpadStore {
	return &scratchpads{h: h, persisted: persisted, memory: memory}
}

type scratchpads struct {
	h                 *History
	persisted, memory ports.ScratchpadStore
}

// route returns the store of the conversation's owner, nil for a discarded
// conversation.
func (s *scratchpads) route(id ports.ConversationID) ports.ScratchpadStore {
	s.h.mu.Lock()
	defer s.h.mu.Unlock()
	switch {
	case s.h.discarded[id]:
		return nil
	case s.h.incognito[id]:
		return s.memory
	default:
		return s.persisted
	}
}

func (s *scratchpads) Scratchpad(ctx context.Context, id ports.ConversationID) (ports.Scratchpad, error) {
	store := s.route(id)
	if store == nil {
		return ports.Scratchpad{}, nil
	}
	return store.Scratchpad(ctx, id) //nolint:wrapcheck // the store's own error
}

func (s *scratchpads) SetScratchpad(ctx context.Context, id ports.ConversationID, content string, at time.Time) (ports.Scratchpad, error) {
	store := s.route(id)
	if store == nil {
		return ports.Scratchpad{}, fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	}
	return store.SetScratchpad(ctx, id, content, at) //nolint:wrapcheck // the store's own error
}
