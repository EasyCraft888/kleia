package attachment

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// SweepGrace is how old an unreferenced blob must be before the startup
// sweep deletes it: a blob stored a moment ago may belong to a message being
// saved (another instance, a clock step).
const SweepGrace = time.Hour

// Keeper holds the attachments the user registered for a message not sent
// yet, and is the only path that deletes blobs. One lock covers registering
// (Put) until the message that references the blob is saved, and deleting a
// conversation until its orphan blobs are removed: a blob is held from its
// registration to the Save of its message, and a deletion never removes a
// held blob. So a conversation deleted while the same bytes are attached
// elsewhere keeps them.
type Keeper struct {
	convs  ports.ConversationStore
	blobs  ports.AttachmentStore
	limits func() ports.AttachmentLimits

	mu   sync.Mutex
	held map[string]*holding
}

// holding is a registered attachment: refs registrations not sent yet, of
// which claimed are in a message being sent.
type holding struct {
	part    ports.AttachmentPart
	refs    int
	claimed int
}

// NewKeeper returns a Keeper; limits gives the current attachment limits
// (nil: the defaults).
func NewKeeper(convs ports.ConversationStore, blobs ports.AttachmentStore, limits func() ports.AttachmentLimits) *Keeper {
	if limits == nil {
		limits = DefaultLimits
	}
	return &Keeper{convs: convs, blobs: blobs, limits: limits, held: map[string]*holding{}}
}

// Register checks and stores the files the user attaches (Add, the files of
// one call together), and holds them until a message that references them is
// saved. It returns their parts, in order.
func (k *Keeper) Register(ctx context.Context, files ...File) ([]ports.AttachmentPart, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	parts, err := Add(ctx, k.blobs, k.limits(), nil, files...)
	if err != nil {
		return nil, err
	}
	for _, p := range parts {
		h := k.held[p.ID]
		if h == nil {
			h = &holding{}
			k.held[p.ID] = h
		}
		// The same bytes registered under another name: the latest name.
		h.part = p
		h.refs++
	}
	return parts, nil
}

// Claim returns the parts of registered attachments for a message, in the
// order of ids, and checks the message against the limits (CheckMessage).
// An id registered by no one is attachment.not_found. The attachments stay
// held until Release.
func (k *Keeper) Claim(ids []string) ([]ports.AttachmentPart, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	parts := make([]ports.AttachmentPart, 0, len(ids))
	for _, id := range ids {
		h := k.held[id]
		if h == nil {
			return nil, fmt.Errorf("attachment: %w", errcode.New(errcode.AttachmentNotFound, "id", id))
		}
		parts = append(parts, h.part)
	}
	if err := CheckMessage(k.limits(), parts); err != nil {
		return nil, err
	}
	for _, id := range ids {
		k.held[id].claimed++
	}
	return parts, nil
}

// Release ends a Claim. saved: the message referencing the ids is saved, so
// the registrations are spent and the database holds the references;
// otherwise (refused, not saved) they stay registered, for the user to send
// again or remove.
func (k *Keeper) Release(ids []string, saved bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, id := range ids {
		h := k.held[id]
		if h == nil {
			continue
		}
		h.claimed = max(h.claimed-1, 0)
		if saved {
			h.refs--
		}
		if h.refs <= 0 && h.claimed == 0 {
			delete(k.held, id)
		}
	}
}

// DeleteConversation deletes a conversation, then the blobs of its
// attachments that no remaining message references and no one holds. An
// unknown conversation is conversation.not_found; a failure of a store is
// returned as is, for the boundary to classify. A blob that cannot be
// deleted is reported after the conversation is gone; the others are
// deleted all the same.
func (k *Keeper) DeleteConversation(ctx context.Context, id ports.ConversationID) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	orphans, err := k.convs.Delete(ctx, id)
	if errors.Is(err, ports.ErrConversationNotFound) {
		return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.ConversationNotFound, err, "id", string(id)))
	}
	if err != nil {
		return fmt.Errorf("attachment: %w", err)
	}
	return k.delete(ctx, slices.DeleteFunc(orphans, k.isHeld))
}

// Discard deletes, when the application quits, the blobs of the
// attachments registered and never sent that no message references. A blob
// in a message still being sent is left to the startup sweep.
func (k *Keeper) Discard(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	referenced, err := k.referenced(ctx)
	if err != nil {
		return err
	}
	var unsent []string
	for id, h := range k.held {
		if h.claimed == 0 {
			delete(k.held, id)
			if !referenced[id] {
				unsent = append(unsent, id)
			}
		}
	}
	return k.delete(ctx, unsent)
}

// Sweep deletes, at startup, the blobs no message references, no one holds,
// and stored more than grace before now: those of a message never saved
// (a crash between Put and Save, a quit before Discard ran).
func (k *Keeper) Sweep(ctx context.Context, now time.Time, grace time.Duration) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	stored, err := k.blobs.List(ctx)
	if err != nil {
		return fmt.Errorf("attachment: %w", err)
	}
	referenced, err := k.referenced(ctx)
	if err != nil {
		return err
	}
	var stale []string
	for _, b := range stored {
		if !referenced[b.ID] && !k.isHeld(b.ID) && now.Sub(b.StoredAt) > grace {
			stale = append(stale, b.ID)
		}
	}
	return k.delete(ctx, stale)
}

func (k *Keeper) isHeld(id string) bool { return k.held[id] != nil }

func (k *Keeper) referenced(ctx context.Context) (map[string]bool, error) {
	ids, err := k.convs.AttachmentIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("attachment: %w", err)
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// delete removes blobs; a failure does not stop the others.
func (k *Keeper) delete(ctx context.Context, ids []string) error {
	var errs []error
	for _, blob := range ids {
		if err := k.blobs.Delete(ctx, blob); err != nil {
			errs = append(errs, fmt.Errorf("attachment %s: %w", blob, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("attachment: %w", errors.Join(errs...))
	}
	return nil
}
