package wails

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// ConversationsChangedEvent tells the frontend to reload the conversation
// list (creation, pinning, renaming, new message).
const ConversationsChangedEvent = "conversations:changed"

// ConversationSummary is a row of the conversation list.
type ConversationSummary struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet,omitempty"`
	Pinned  bool   `json:"pinned"`
	// Tainted: the conversation contains external content.
	Tainted bool `json:"tainted"`
	// Project is the id of the project the conversation belongs to, ""
	// for none (ADR 0082).
	Project string `json:"project"`
	// UpdatedAt is an RFC 3339 date, formatted by the frontend.
	UpdatedAt string `json:"updatedAt"`
}

// ConversationService exposes the conversation list to the frontend.
type ConversationService struct {
	store  ports.ConversationStore
	now    func() time.Time
	notify func(event string)
	open   func(context.Context) (ports.ConversationID, error)
	// remove deletes a conversation with everything it owns (nil: the
	// store's Delete alone).
	remove func(context.Context, ports.ConversationID) error
}

// WithRemover makes Delete go through remove: stopping the running request,
// then deleting the conversation and the blobs of its attachments. It is a
// function, not a method, so that Wails does not bind it.
func WithRemover(s *ConversationService, remove func(context.Context, ports.ConversationID) error) *ConversationService {
	s.remove = remove
	return s
}

// NewConversationServiceWithOpener is NewConversationService whose Create
// opens its conversation through open (the history switch, E15-3) instead of
// saving one in the store itself. It is a function, not a method, so that
// Wails does not bind it.
func NewConversationServiceWithOpener(store ports.ConversationStore, notify func(event string), open func(context.Context) (ports.ConversationID, error)) *ConversationService {
	s := NewConversationService(store, notify)
	s.open = open
	return s
}

// NewConversationService creates the service. notify emits a Wails event
// (nil: none).
func NewConversationService(store ports.ConversationStore, notify func(event string)) *ConversationService {
	if notify == nil {
		notify = func(string) {}
	}
	return &ConversationService{store: store, now: time.Now, notify: notify}
}

func summaries(in []ports.ConversationSummary) []ConversationSummary {
	out := make([]ConversationSummary, 0, len(in))
	for _, c := range in {
		out = append(out, ConversationSummary{
			ID: string(c.ID), Title: c.Title, Snippet: c.Snippet, Pinned: c.Pinned, Tainted: c.Contaminated,
			Project: string(c.Project), UpdatedAt: c.UpdatedAt.Format(time.RFC3339),
		})
	}
	return out
}

// List returns the conversations, pinned first, then the most recent.
func (s *ConversationService) List(ctx context.Context) ([]ConversationSummary, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	return summaries(list), nil
}

// Search searches the titles and the messages, by relevance.
func (s *ConversationService) Search(ctx context.Context, query string) ([]ConversationSummary, error) {
	if strings.TrimSpace(query) == "" {
		return s.List(ctx)
	}
	list, err := s.store.Search(ctx, query)
	if err != nil {
		return nil, fail(err)
	}
	return summaries(list), nil
}

// Create creates an empty conversation and returns it.
func (s *ConversationService) Create(ctx context.Context) (ConversationSummary, error) {
	now := s.now()
	if s.open != nil {
		id, err := s.open(ctx)
		if err != nil {
			return ConversationSummary{}, fail(err)
		}
		s.notify(ConversationsChangedEvent)
		return summaries([]ports.ConversationSummary{{ID: id, UpdatedAt: now}})[0], nil
	}
	c := ports.Conversation{ID: NewConversationID(), CreatedAt: now, UpdatedAt: now}
	if err := s.store.Save(ctx, c); err != nil {
		return ConversationSummary{}, fail(err)
	}
	s.notify(ConversationsChangedEvent)
	return summaries([]ports.ConversationSummary{{ID: c.ID, UpdatedAt: now}})[0], nil
}

// SetPinned pins or unpins a conversation.
func (s *ConversationService) SetPinned(ctx context.Context, id string, pinned bool) error {
	if err := s.store.SetPinned(ctx, ports.ConversationID(id), pinned); err != nil {
		return fail(withID(err, id))
	}
	s.notify(ConversationsChangedEvent)
	return nil
}

// Rename changes the title of a conversation.
func (s *ConversationService) Rename(ctx context.Context, id, title string) error {
	c, err := s.store.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return fail(withID(err, id))
	}
	c.Title = strings.TrimSpace(title)
	if err := s.store.Save(ctx, c); err != nil {
		return fail(err)
	}
	s.notify(ConversationsChangedEvent)
	return nil
}

// Delete deletes a conversation, its messages and the attachments no other
// conversation uses. It cannot be undone.
func (s *ConversationService) Delete(ctx context.Context, id string) error {
	var err error
	if s.remove != nil {
		err = s.remove(ctx, ports.ConversationID(id))
	} else {
		_, err = s.store.Delete(ctx, ports.ConversationID(id))
	}
	if err != nil {
		return fail(withID(err, id))
	}
	s.notify(ConversationsChangedEvent)
	return nil
}

// withID attaches the conversation id to a not-found error.
func withID(err error, id string) error {
	if coded := Classify(err); coded.Code == errcode.ConversationNotFound {
		return errcode.Wrap(errcode.ConversationNotFound, err, "id", id)
	}
	return err
}

// NewConversationID returns a random conversation id.
func NewConversationID() ports.ConversationID {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return ports.ConversationID(hex.EncodeToString(b[:]))
}
