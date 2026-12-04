package history

import (
	"context"
	"fmt"

	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Fork copies the source conversation up to the end of the turn at index,
// a final answer of the model, into a new conversation titled title (ADR
// 0091), and returns its summary. The copy lives in the store of its
// source (an incognito conversation held in memory forks in memory) and
// keeps the source's own settings; it is undone when they cannot be saved. The
// current conversation is left as it is: the interface opens the copy.
// An index naming no final answer is command.invalid_arguments.
func (h *History) Fork(ctx context.Context, source ports.ConversationID, index int, title string) (ports.ConversationSummary, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.discarded[source] {
		return ports.ConversationSummary{}, fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	}
	inMemory := h.incognito[source]
	store, settingsStore := h.d.Persisted, h.d.PersistedSettings
	if inMemory {
		store, settingsStore = h.d.Memory, h.d.MemorySettings
	}
	original, err := store.Load(ctx, source)
	if err != nil {
		return ports.ConversationSummary{}, err //nolint:wrapcheck // the store's own error
	}
	copied, ok := conversation.Fork(original, index, h.d.NewID(), title, h.d.Now())
	if !ok {
		return ports.ConversationSummary{}, fmt.Errorf("history: %w", errcode.New(errcode.CommandInvalidArguments))
	}
	if inMemory {
		h.incognito[copied.ID] = true
	}
	if err := store.Save(ctx, copied); err != nil {
		delete(h.incognito, copied.ID)
		return ports.ConversationSummary{}, fmt.Errorf("history: %w", err)
	}
	if err := copySettings(ctx, settingsStore, source, copied.ID); err != nil {
		// A copy without its source's settings would follow the user's
		// defaults: undo it.
		_, _ = store.Delete(ctx, copied.ID)
		delete(h.incognito, copied.ID)
		return ports.ConversationSummary{}, err
	}
	return ports.ConversationSummary{
		ID: copied.ID, Title: copied.Title, Contaminated: copied.Contaminated,
		Incognito: copied.Incognito, UpdatedAt: copied.UpdatedAt,
	}, nil
}

// copySettings saves a copy of the source's own settings for the fork, in
// the settings store of their owner; a source without settings of its own
// gives a fork without them. Nothing is copied without a settings store.
func copySettings(ctx context.Context, store ports.ConversationSettingsStore, source, fork ports.ConversationID) error {
	if store == nil {
		return nil
	}
	set, found, err := store.ConversationSettings(ctx, source)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if !found {
		return nil
	}
	if err := store.SetConversationSettings(ctx, fork, set.Clone()); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}
