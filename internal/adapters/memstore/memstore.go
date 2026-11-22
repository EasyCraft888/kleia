// Package memstore is an in-memory ports.ConversationStore. It holds the
// incognito conversations (ADR 0030): nothing is ever written to disk, and
// everything is gone when the process ends.
package memstore

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.ConversationStore = (*Store)(nil)

type entry struct {
	conv   ports.Conversation
	pinned bool
}

// Store keeps conversations in memory.
type Store struct {
	mu    sync.Mutex
	convs map[ports.ConversationID]entry
}

// New creates an empty store.
func New() *Store { return &Store{convs: map[ports.ConversationID]entry{}} }

func clone(c ports.Conversation) ports.Conversation {
	c.Messages = slices.Clone(c.Messages)
	return c
}

// Save stores or replaces a conversation.
func (s *Store) Save(_ context.Context, c ports.Conversation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.convs[c.ID]
	e.conv = clone(c)
	s.convs[c.ID] = e
	return nil
}

// Load returns a conversation, or ports.ErrConversationNotFound.
func (s *Store) Load(_ context.Context, id ports.ConversationID) (ports.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.convs[id]
	if !ok {
		return ports.Conversation{}, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	return clone(e.conv), nil
}

// Delete forgets a conversation; an unknown one is ignored.
func (s *Store) Delete(id ports.ConversationID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.convs, id)
}

// List returns the conversations, pinned first, then the most recent.
func (s *Store) List(_ context.Context) ([]ports.ConversationSummary, error) {
	return s.summaries(func(ports.Conversation) bool { return true }), nil
}

// Search returns the conversations whose title or text contains the query,
// case-insensitively.
func (s *Store) Search(_ context.Context, query string) ([]ports.ConversationSummary, error) {
	q := strings.ToLower(query)
	return s.summaries(func(c ports.Conversation) bool {
		if strings.Contains(strings.ToLower(c.Title), q) {
			return true
		}
		for _, m := range c.Messages {
			for _, p := range m.Parts {
				if t, ok := p.(ports.TextPart); ok && strings.Contains(strings.ToLower(t.Text), q) {
					return true
				}
			}
		}
		return false
	}), nil
}

func (s *Store) summaries(keep func(ports.Conversation) bool) []ports.ConversationSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ports.ConversationSummary{}
	for _, e := range s.convs {
		if keep(e.conv) {
			out = append(out, ports.ConversationSummary{
				ID: e.conv.ID, Title: e.conv.Title, Pinned: e.pinned,
				Contaminated: e.conv.Contaminated, UpdatedAt: e.conv.UpdatedAt,
			})
		}
	}
	slices.SortFunc(out, func(a, b ports.ConversationSummary) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	return out
}

// SetPinned pins or unpins a conversation.
func (s *Store) SetPinned(_ context.Context, id ports.ConversationID, pinned bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.convs[id]
	if !ok {
		return fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	e.pinned = pinned
	s.convs[id] = e
	return nil
}
