// Package memstore is an in-memory ports.ConversationStore. It holds the
// incognito conversations (ADR 0036): nothing is ever written to disk, and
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

var (
	_ ports.ConversationStore = (*Store)(nil)
	_ ports.ScratchpadStore   = (*Store)(nil)
)

// entry is a conversation and what goes with it: forgetting or deleting it
// drops its scratchpad and its settings too.
type entry struct {
	conv       ports.Conversation
	pinned     bool
	scratchpad ports.Scratchpad
	settings   *ports.ConversationSettings // nil: none saved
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

// Forget drops a conversation for good; an unknown one is ignored.
func (s *Store) Forget(id ports.ConversationID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.convs, id)
}

// Delete removes a conversation. The attachments of an incognito
// conversation are held by the attachment keeper, not saved anywhere, so
// there is no orphan to report.
func (s *Store) Delete(_ context.Context, id ports.ConversationID) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.convs[id]; !ok {
		return nil, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	delete(s.convs, id)
	return nil, nil
}

// AttachmentIDs is empty: the sweep of unreferenced blobs concerns the saved
// conversations only.
func (s *Store) AttachmentIDs(context.Context) ([]string, error) { return nil, nil }

// SavedSummary is always nil: an incognito conversation never reuses, nor
// offers, a summary across conversations.
func (s *Store) SavedSummary(context.Context, string) (*ports.AttachmentDerived, error) {
	return nil, nil
}

// SavedTranscript is always nil, as SavedSummary: an incognito conversation
// never reuses a transcript across conversations.
func (s *Store) SavedTranscript(context.Context, string) (*ports.AttachmentTranscript, error) {
	return nil, nil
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
				Contaminated: e.conv.Contaminated, Incognito: e.conv.Incognito, UpdatedAt: e.conv.UpdatedAt,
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
