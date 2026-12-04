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
	// fork copies a conversation up to an answer (nil: no fork).
	fork func(context.Context, ports.ConversationID, int, string) (ports.ConversationSummary, error)
}

// WithForker makes Fork go through fork (History.Fork, ADR 0091). It is a
// function, not a method, so that Wails does not bind it.
func WithForker(service *ConversationService, fork func(context.Context, ports.ConversationID, int, string) (ports.ConversationSummary, error)) *ConversationService {
	service.fork = fork
	return service
}

// WithRemover makes Delete go through remove: stopping the running request,
// then deleting the conversation and the blobs of its attachments. It is a
// function, not a method, so that Wails does not bind it.
func WithRemover(service *ConversationService, remove func(context.Context, ports.ConversationID) error) *ConversationService {
	service.remove = remove
	return service
}

// NewConversationServiceWithOpener is NewConversationService whose Create
// opens its conversation through open (the history switch, E15-3) instead of
// saving one in the store itself. It is a function, not a method, so that
// Wails does not bind it.
func NewConversationServiceWithOpener(store ports.ConversationStore, notify func(event string), open func(context.Context) (ports.ConversationID, error)) *ConversationService {
	service := NewConversationService(store, notify)
	service.open = open
	return service
}

// NewConversationService creates the service. notify emits a Wails event
// (nil: none).
func NewConversationService(store ports.ConversationStore, notify func(event string)) *ConversationService {
	if notify == nil {
		notify = func(string) {}
	}
	return &ConversationService{store: store, now: time.Now, notify: notify}
}

func summaries(listed []ports.ConversationSummary) []ConversationSummary {
	out := make([]ConversationSummary, 0, len(listed))
	for _, summary := range listed {
		out = append(out, ConversationSummary{
			ID: string(summary.ID), Title: summary.Title, Snippet: summary.Snippet, Pinned: summary.Pinned, Tainted: summary.Contaminated,
			UpdatedAt: summary.UpdatedAt.Format(time.RFC3339),
		})
	}
	return out
}

// List returns the conversations, pinned first, then the most recent.
func (service *ConversationService) List(ctx context.Context) ([]ConversationSummary, error) {
	list, err := service.store.List(ctx)
	if err != nil {
		return nil, fail(err)
	}
	return summaries(list), nil
}

// Search searches the titles and the messages, by relevance.
func (service *ConversationService) Search(ctx context.Context, query string) ([]ConversationSummary, error) {
	if strings.TrimSpace(query) == "" {
		return service.List(ctx)
	}
	list, err := service.store.Search(ctx, query)
	if err != nil {
		return nil, fail(err)
	}
	return summaries(list), nil
}

// Create creates an empty conversation and returns it.
func (service *ConversationService) Create(ctx context.Context) (ConversationSummary, error) {
	now := service.now()
	if service.open != nil {
		id, err := service.open(ctx)
		if err != nil {
			return ConversationSummary{}, fail(err)
		}
		service.notify(ConversationsChangedEvent)
		return summaries([]ports.ConversationSummary{{ID: id, UpdatedAt: now}})[0], nil
	}
	conversation := ports.Conversation{ID: NewConversationID(), CreatedAt: now, UpdatedAt: now}
	if err := service.store.Save(ctx, conversation); err != nil {
		return ConversationSummary{}, fail(err)
	}
	service.notify(ConversationsChangedEvent)
	return summaries([]ports.ConversationSummary{{ID: conversation.ID, UpdatedAt: now}})[0], nil
}

// SetPinned pins or unpins a conversation.
func (service *ConversationService) SetPinned(ctx context.Context, id string, pinned bool) error {
	if err := service.store.SetPinned(ctx, ports.ConversationID(id), pinned); err != nil {
		return fail(withID(err, id))
	}
	service.notify(ConversationsChangedEvent)
	return nil
}

// Rename changes the title of a conversation.
func (service *ConversationService) Rename(ctx context.Context, id, title string) error {
	conversation, err := service.store.Load(ctx, ports.ConversationID(id))
	if err != nil {
		return fail(withID(err, id))
	}
	conversation.Title = strings.TrimSpace(title)
	if err := service.store.Save(ctx, conversation); err != nil {
		return fail(err)
	}
	service.notify(ConversationsChangedEvent)
	return nil
}

// Delete deletes a conversation, its messages and the attachments no other
// conversation uses. It cannot be undone.
func (service *ConversationService) Delete(ctx context.Context, id string) error {
	var err error
	if service.remove != nil {
		err = service.remove(ctx, ports.ConversationID(id))
	} else {
		_, err = service.store.Delete(ctx, ports.ConversationID(id))
	}
	if err != nil {
		return fail(withID(err, id))
	}
	service.notify(ConversationsChangedEvent)
	return nil
}

// Fork copies the conversation up to the end of the answer whose turn opens
// at index (ChatMessage.Index), under title, and returns the copy, which
// the interface opens at once (ADR 0091). A turn that is no final answer
// is command.invalid_arguments.
func (service *ConversationService) Fork(ctx context.Context, id string, index int, title string) (ConversationSummary, error) {
	if service.fork == nil {
		return ConversationSummary{}, fail(errcode.New(errcode.Internal))
	}
	title = strings.TrimSpace(title)
	copied, err := service.fork(ctx, ports.ConversationID(id), index, title)
	if err != nil {
		return ConversationSummary{}, fail(withID(err, id))
	}
	service.notify(ConversationsChangedEvent)
	return summaries([]ports.ConversationSummary{copied})[0], nil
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
	var random [12]byte
	_, _ = rand.Read(random[:])
	return ports.ConversationID(hex.EncodeToString(random[:]))
}
