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
	conversation ports.Conversation
	pinned       bool
	scratchpad   ports.Scratchpad
	settings     *ports.ConversationSettings // nil: none saved
}

// Store keeps conversations in memory.
type Store struct {
	mu            sync.Mutex
	conversations map[ports.ConversationID]entry
}

// New creates an empty store.
func New() *Store { return &Store{conversations: map[ports.ConversationID]entry{}} }

func clone(conversation ports.Conversation) ports.Conversation {
	conversation.Messages = slices.Clone(conversation.Messages)
	return conversation
}

// Save stores or replaces a conversation, as the SQLite store does: a
// title already stored is kept, and whether the user chose it, which change
// through SetTitle and ReplaceTitle.
func (store *Store) Save(_ context.Context, conversation ports.Conversation) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry := store.conversations[conversation.ID]
	if entry.conversation.Title != "" {
		conversation.Title = entry.conversation.Title
	}
	conversation.TitleByUser = entry.conversation.TitleByUser
	entry.conversation = clone(conversation)
	store.conversations[conversation.ID] = entry
	return nil
}

// Load returns a conversation, or ports.ErrConversationNotFound.
func (store *Store) Load(_ context.Context, id ports.ConversationID) (ports.Conversation, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return ports.Conversation{}, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	return clone(entry.conversation), nil
}

// Forget drops a conversation for good; an unknown one is ignored.
func (store *Store) Forget(id ports.ConversationID) {
	store.mu.Lock()
	defer store.mu.Unlock()
	delete(store.conversations, id)
}

// Delete removes a conversation. The attachments of an incognito
// conversation are held by the attachment keeper, not saved anywhere, so
// there is no orphan to report.
func (store *Store) Delete(_ context.Context, id ports.ConversationID) ([]string, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, ok := store.conversations[id]; !ok {
		return nil, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	delete(store.conversations, id)
	return nil, nil
}

// AttachmentIDs is empty: the sweep of unreferenced blobs concerns the saved
// conversations only.
func (store *Store) AttachmentIDs(context.Context) ([]string, error) { return nil, nil }

// SavedSummary is always nil: an incognito conversation never reuses, nor
// offers, a summary across conversations.
func (store *Store) SavedSummary(context.Context, string) (*ports.AttachmentDerived, error) {
	return nil, nil
}

// SavedTranscript is always nil, as SavedSummary: an incognito conversation
// never reuses a transcript across conversations.
func (store *Store) SavedTranscript(context.Context, string) (*ports.AttachmentTranscript, error) {
	return nil, nil
}

// List returns the conversations, pinned first, then the most recent.
func (store *Store) List(_ context.Context) ([]ports.ConversationSummary, error) {
	return store.summaries(func(ports.Conversation) bool { return true }), nil
}

// Search returns the conversations whose title or text contains the query,
// case-insensitively.
func (store *Store) Search(_ context.Context, query string) ([]ports.ConversationSummary, error) {
	lowered := strings.ToLower(query)
	return store.summaries(func(conversation ports.Conversation) bool {
		if strings.Contains(strings.ToLower(conversation.Title), lowered) {
			return true
		}
		for _, message := range conversation.Messages {
			for _, part := range message.Parts {
				if part, ok := part.(ports.TextPart); ok && strings.Contains(strings.ToLower(part.Text), lowered) {
					return true
				}
			}
		}
		return false
	}), nil
}

func (store *Store) summaries(keep func(ports.Conversation) bool) []ports.ConversationSummary {
	store.mu.Lock()
	defer store.mu.Unlock()
	out := []ports.ConversationSummary{}
	for _, entry := range store.conversations {
		if keep(entry.conversation) {
			out = append(out, ports.ConversationSummary{
				ID: entry.conversation.ID, Title: entry.conversation.Title, Pinned: entry.pinned,
				Contaminated: entry.conversation.Contaminated, Incognito: entry.conversation.Incognito, UpdatedAt: entry.conversation.UpdatedAt,
			})
		}
	}
	slices.SortFunc(out, func(first, second ports.ConversationSummary) int {
		if first.Pinned != second.Pinned {
			if first.Pinned {
				return -1
			}
			return 1
		}
		return second.UpdatedAt.Compare(first.UpdatedAt)
	})
	return out
}

// SetPinned pins or unpins a conversation.
func (store *Store) SetPinned(_ context.Context, id ports.ConversationID, pinned bool) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	entry.pinned = pinned
	store.conversations[id] = entry
	return nil
}

// SetTitle sets the title the user chose.
func (store *Store) SetTitle(_ context.Context, id ports.ConversationID, title string) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	entry.conversation.Title, entry.conversation.TitleByUser = title, true
	store.conversations[id] = entry
	return nil
}

// ReplaceTitle replaces a title the user did not choose that is still from.
func (store *Store) ReplaceTitle(_ context.Context, id ports.ConversationID, from, title string) (bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	entry, ok := store.conversations[id]
	if !ok {
		return false, fmt.Errorf("memstore: %w", ports.ErrConversationNotFound)
	}
	if entry.conversation.TitleByUser || entry.conversation.Title != from {
		return false, nil
	}
	entry.conversation.Title = title
	store.conversations[id] = entry
	return true, nil
}
