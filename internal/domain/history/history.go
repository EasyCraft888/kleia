// Package history is the History switch of incognito (E15-3, ADR 0036). It
// is the conversation store the application uses: it routes each
// conversation to the persisted store or to an in-memory one according to
// the incognito state when the conversation was created, and rotates the
// current conversation when incognito is turned on or off.
package history

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// MemoryStore is the in-memory store of the incognito conversations. It can
// forget a conversation for good.
type MemoryStore interface {
	ports.ConversationStore
	Forget(id ports.ConversationID)
}

// Deps are the dependencies of a History.
type Deps struct {
	Persisted ports.ConversationStore // normal conversations (SQLite)
	Memory    MemoryStore             // incognito conversations
	Mode      ports.Incognito
	NewID     func() ports.ConversationID // optional
	Now       func() time.Time            // optional
	// OnCurrent is told the new current conversation after each rotation
	// (optional).
	OnCurrent func(ports.ConversationID)
	// Defaults are the user's current settings (ADR 0069): a new
	// conversation gets a copy of them, and one without settings follows
	// them. Optional: nil, no copy is saved.
	Defaults func() ports.ConversationSettings
	// PersistedSettings and MemorySettings keep the settings of the normal
	// and of the incognito conversations; required with Defaults.
	PersistedSettings ports.ConversationSettingsStore
	MemorySettings    ports.ConversationSettingsStore
	// SaveDefaultGrant saves a dedicated grant of contaminated
	// conversations in the user's settings and applies it at once (ADR
	// 0079). Optional: nil, a grant cannot be saved to the defaults.
	SaveDefaultGrant func(context.Context, ports.Grant) error
}

// History routes conversations; it is a ports.ConversationStore and a
// ports.Incognito (toggling through it rotates the conversation).
type History struct {
	d  Deps
	mu sync.Mutex
	// settingsMu serialises the read-modify-writes of the conversations'
	// settings (UpdateConversationSettings): the user's and the grants.
	settingsMu sync.Mutex
	// incognito: the conversations held in memory, by id. The owner is
	// recorded at creation and never changes.
	incognito map[ports.ConversationID]bool
	// discarded: incognito conversations that are gone; a late Save must not
	// bring them back.
	discarded map[ports.ConversationID]bool
	current   ports.ConversationID
	cancel    func(ports.ConversationID) bool
}

var (
	_ ports.ConversationStore = (*History)(nil)
	_ ports.Incognito         = (*History)(nil)
)

// New creates a History.
func New(d Deps) (*History, error) {
	if d.Persisted == nil || d.Memory == nil || d.Mode == nil {
		return nil, errors.New("history: persisted store, memory store and mode are required")
	}
	if d.Defaults != nil && (d.PersistedSettings == nil || d.MemorySettings == nil) {
		return nil, errors.New("history: settings defaults need both settings stores")
	}
	if d.NewID == nil {
		d.NewID = newID
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &History{d: d, incognito: map[ports.ConversationID]bool{}, discarded: map[ports.ConversationID]bool{}}, nil
}

func newID() ports.ConversationID {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return ports.ConversationID(hex.EncodeToString(b[:]))
}

// SetCanceller sets what stops the running request of a conversation about
// to be discarded (session.Manager.Cancel). It is a setter because the
// manager is built over the history.
func (h *History) SetCanceller(cancel func(ports.ConversationID) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cancel = cancel
}

// Current is the current conversation, "" until the first Open or toggle.
func (h *History) Current() ports.ConversationID {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.current
}

// Open creates an empty conversation and makes it current. It is incognito
// if incognito is on with the History switch in effect at this moment, for
// its whole life.
//
// The current conversation is reused instead when it is still empty,
// belongs to the mode in effect and to no project, so that "new
// conversation" clicked twice does not pile up empty conversations.
func (h *History) Open(ctx context.Context) (ports.ConversationID, error) {
	return h.OpenIn(ctx, nil)
}

// OpenIn is Open whose new conversation and its copy of the user's
// defaults (ADR 0069) go through apply before they are saved (ADR 0082:
// a conversation created in a project); an error from apply saves
// nothing. The current empty conversation is reused only if it already
// belongs to the project apply gives (its Project). apply runs under the
// history's lock, maybe twice: it must only change its arguments, never
// call the history. A nil apply is Open.
func (h *History) OpenIn(ctx context.Context, apply func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c, ok := h.emptyCurrent(ctx); ok {
		reused, err := h.reuse(ctx, c, apply)
		if err != nil || reused {
			return c.ID, err
		}
	}
	return h.open(ctx, apply)
}

// emptyCurrent returns the current conversation when it has no message and
// is in the store of the mode in effect. Called with h.mu held.
func (h *History) emptyCurrent(ctx context.Context) (ports.Conversation, bool) {
	if h.current == "" || h.discarded[h.current] {
		return ports.Conversation{}, false
	}
	st := h.d.Mode.State()
	inc := st.Active && st.Switches.History
	if h.incognito[h.current] != inc {
		return ports.Conversation{}, false
	}
	c, err := h.storeOf(inc).Load(ctx, h.current)
	return c, err == nil && len(c.Messages) == 0
}

// reuse starts the empty current conversation c again from the user's
// current defaults, passed through apply, when it stays in its project;
// reused false leaves it untouched. Called with h.mu held.
func (h *History) reuse(ctx context.Context, c ports.Conversation,
	apply func(*ports.Conversation, *ports.ConversationSettings) error,
) (reused bool, err error) {
	inc := h.incognito[c.ID]
	var project ports.ProjectID
	if store := h.settingsOf(inc); store != nil {
		before, _, err := store.ConversationSettings(ctx, c.ID)
		if err != nil {
			return false, fmt.Errorf("history: %w", err)
		}
		project = before.Project
	}
	set := h.defaults()
	if apply != nil {
		if err := apply(&c, &set); err != nil {
			return false, err
		}
		if set.Project != project {
			return false, nil
		}
		if err := h.storeOf(inc).Save(ctx, c); err != nil {
			return false, fmt.Errorf("history: %w", err)
		}
	} else if project != "" {
		return false, nil
	}
	// A new conversation starts from the user's current defaults, even
	// when the empty one is reused.
	return true, h.saveSettings(ctx, c.ID, inc, set, apply != nil)
}

func (h *History) open(ctx context.Context, apply func(*ports.Conversation, *ports.ConversationSettings) error) (ports.ConversationID, error) {
	st := h.d.Mode.State()
	inc := st.Active && st.Switches.History
	now := h.d.Now()
	// Created with incognito on, it stays incognito even when the History
	// switch off persists it: it is never indexed (ADR 0066).
	c := ports.Conversation{ID: h.d.NewID(), Incognito: st.Active, CreatedAt: now, UpdatedAt: now}
	set := h.defaults()
	if apply != nil {
		if err := apply(&c, &set); err != nil {
			return "", err
		}
	}
	store := h.storeOf(inc)
	if inc {
		h.incognito[c.ID] = true
	}
	if err := store.Save(ctx, c); err != nil {
		delete(h.incognito, c.ID)
		return "", fmt.Errorf("history: %w", err)
	}
	if err := h.saveSettings(ctx, c.ID, inc, set, apply != nil); err != nil {
		// Without its copy it would silently follow the defaults: undo it.
		_, _ = store.Delete(ctx, c.ID)
		delete(h.incognito, c.ID)
		return "", err
	}
	h.current = c.ID
	return c.ID, nil
}

// storeOf is the conversation store of the normal or of the incognito
// conversations.
func (h *History) storeOf(incognito bool) ports.ConversationStore {
	if incognito {
		return h.d.Memory
	}
	return h.d.Persisted
}

// Activate turns incognito on, then opens a new conversation in the new mode.
func (h *History) Activate(ctx context.Context) error { return h.toggle(ctx, h.d.Mode.Activate) }

// Deactivate turns incognito off, discards the incognito conversations and
// opens a new normal conversation.
func (h *History) Deactivate(ctx context.Context) error { return h.toggle(ctx, h.d.Mode.Deactivate) }

func (h *History) toggle(ctx context.Context, change func(context.Context) error) error {
	h.mu.Lock()
	before := h.d.Mode.State().Active
	if err := change(ctx); err != nil {
		h.mu.Unlock()
		return fmt.Errorf("history: %w", err)
	}
	if h.d.Mode.State().Active == before {
		h.mu.Unlock()
		return nil
	}
	h.discardAll()
	id, err := h.open(ctx, nil)
	cb := h.d.OnCurrent
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if cb != nil {
		cb(id)
	}
	return nil
}

// discardAll cancels the running requests of the incognito conversations and
// forgets them; the caller holds the lock. The cancel only asks the request
// to stop: its late Save meets the tombstone.
func (h *History) discardAll() {
	for id := range h.incognito {
		if h.cancel != nil {
			h.cancel(id)
		}
		h.d.Memory.Forget(id)
		h.discarded[id] = true
		delete(h.incognito, id)
	}
}

// IsIncognito tells whether the conversation is an incognito one, current or
// already discarded.
func (h *History) IsIncognito(id ports.ConversationID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.incognito[id] || h.discarded[id]
}

// Save routes by the owner recorded at creation; a discarded incognito
// conversation is never brought back.
func (h *History) Save(ctx context.Context, c ports.Conversation) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.discarded[c.ID] {
		return fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	}
	if h.incognito[c.ID] {
		return h.d.Memory.Save(ctx, c) //nolint:wrapcheck // the store's own error
	}
	return h.d.Persisted.Save(ctx, c) //nolint:wrapcheck // the store's own error
}

// Load routes by the owner; a discarded conversation is not found.
func (h *History) Load(ctx context.Context, id ports.ConversationID) (ports.Conversation, error) {
	h.mu.Lock()
	inc, gone := h.incognito[id], h.discarded[id]
	h.mu.Unlock()
	if gone {
		return ports.Conversation{}, fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	}
	if inc {
		return h.d.Memory.Load(ctx, id) //nolint:wrapcheck // the store's own error
	}
	return h.d.Persisted.Load(ctx, id) //nolint:wrapcheck // the store's own error
}

// List lists the persisted conversations only.
func (h *History) List(ctx context.Context) ([]ports.ConversationSummary, error) {
	return h.d.Persisted.List(ctx) //nolint:wrapcheck // the store's own error
}

// Search searches the persisted conversations only.
func (h *History) Search(ctx context.Context, query string) ([]ports.ConversationSummary, error) {
	return h.d.Persisted.Search(ctx, query) //nolint:wrapcheck // the store's own error
}

// SetPinned acts on the persisted conversations only.
func (h *History) SetPinned(ctx context.Context, id ports.ConversationID, pinned bool) error {
	return h.d.Persisted.SetPinned(ctx, id, pinned) //nolint:wrapcheck // the store's own error
}

// Delete routes by the owner; deleting an incognito conversation forgets it.
func (h *History) Delete(ctx context.Context, id ports.ConversationID) ([]string, error) {
	h.mu.Lock()
	inc, gone := h.incognito[id], h.discarded[id]
	h.mu.Unlock()
	if gone {
		return nil, fmt.Errorf("history: %w", ports.ErrConversationNotFound)
	}
	store := h.d.Persisted
	if inc {
		store = h.d.Memory
	}
	orphans, err := store.Delete(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's own error
	}
	h.mu.Lock()
	if h.current == id {
		h.current = ""
	}
	h.mu.Unlock()
	return orphans, nil
}

// AttachmentIDs lists the attachments the persisted conversations reference.
func (h *History) AttachmentIDs(ctx context.Context) ([]string, error) {
	return h.d.Persisted.AttachmentIDs(ctx) //nolint:wrapcheck // the store's own error
}

// SavedSummary reads the persisted conversations only.
func (h *History) SavedSummary(ctx context.Context, id string) (*ports.AttachmentDerived, error) {
	return h.d.Persisted.SavedSummary(ctx, id) //nolint:wrapcheck // the store's own error
}

// SavedTranscript reads the persisted conversations only.
func (h *History) SavedTranscript(ctx context.Context, id string) (*ports.AttachmentTranscript, error) {
	return h.d.Persisted.SavedTranscript(ctx, id) //nolint:wrapcheck // the store's own error
}

// State is the state of the mode.
func (h *History) State() ports.IncognitoState { return h.d.Mode.State() }

// Subscribe subscribes to the mode.
func (h *History) Subscribe() (<-chan ports.IncognitoState, func()) { return h.d.Mode.Subscribe() }
