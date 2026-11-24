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

	// onDelete is told each blob deleted (the copies of the interface).
	onDelete func(id string)
	// onConvDeleted is told each conversation deleted (its schedules).
	onConvDeleted func(ctx context.Context, id ports.ConversationID)
	// converter turns HEIC photos into JPEG; nil: none.
	converter ports.ImageConverter
	// extractor reads the text of documents (PDF); nil: none.
	extractor ports.TextExtractor
	// forgotten is told the id of each attachment no one holds any more
	// (OnForget); nil: no one listens.
	forgotten func(id string)

	mu   sync.Mutex
	held map[string]*holding
}

// KeeperOption completes a Keeper.
type KeeperOption func(*Keeper)

// WithOnDelete calls fn with the id of each blob the Keeper deletes, under
// its lock: what was derived from the blob (a copy the user opened) goes
// with it. fn must not call the Keeper.
func WithOnDelete(fn func(id string)) KeeperOption {
	return func(k *Keeper) { k.onDelete = fn }
}

// WithOnConversationDeleted calls fn with the id of each conversation the
// Keeper deletes, once it is gone and before its blobs are: the schedules
// of that conversation are cancelled (E22-4). fn runs under the Keeper's
// lock, on a context the caller cannot cancel; it reports nothing and must
// not call the Keeper.
func WithOnConversationDeleted(fn func(ctx context.Context, id ports.ConversationID)) KeeperOption {
	return func(k *Keeper) { k.onConvDeleted = fn }
}

// OnForget calls fn with the id of each attachment no one holds any more
// (removed before sending, discarded at quit, its message refused and its
// registrations gone), under the Keeper's lock: the session cancels a
// summary being made of it. fn must not call the Keeper.
func (k *Keeper) OnForget(fn func(id string)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.forgotten = fn
}

func (k *Keeper) forget(id string) {
	delete(k.held, id)
	if k.forgotten != nil {
		k.forgotten(id)
	}
}

// holding is a registered attachment: its registrations, one per file the
// user attached with these bytes, under that file's name.
type holding struct {
	part ports.AttachmentPart
	regs []*registration
	// summary is the summary made of these bytes (E17-9); its blob is held
	// with them.
	summary *ports.AttachmentDerived
}

// registration is one file attached with the bytes of a holding. claimed:
// in a message being sent; removed: the user removed it while it was.
type registration struct {
	name    string
	claimed bool
	removed bool
}

// find returns the first registration under name that matches.
func (h *holding) find(name string, match func(*registration) bool) int {
	return slices.IndexFunc(h.regs, func(r *registration) bool { return r.name == name && match(r) })
}

func (h *holding) drop(i int) { h.regs = slices.Delete(h.regs, i, i+1) }

func (h *holding) claimed() bool {
	return slices.ContainsFunc(h.regs, func(r *registration) bool { return r.claimed })
}

func (h *holding) named(name string) ports.AttachmentPart {
	p := h.part
	p.Name = name
	return p
}

// NewKeeper returns a Keeper; limits gives the current attachment limits
// (nil: the defaults).
func NewKeeper(convs ports.ConversationStore, blobs ports.AttachmentStore, limits func() ports.AttachmentLimits, opts ...KeeperOption) *Keeper {
	if limits == nil {
		limits = DefaultLimits
	}
	k := &Keeper{convs: convs, blobs: blobs, limits: limits, held: map[string]*holding{}}
	for _, opt := range opts {
		opt(k)
	}
	return k
}

// Register checks and stores the files the user attaches (Add, the files of
// one call together), and holds them until a message that references them is
// saved. It returns their parts, in order. A HEIC photo is converted to
// JPEG first (WithImageConverter); a PDF is opened for its page count
// (WithTextExtractor).
func (k *Keeper) Register(ctx context.Context, files ...File) ([]ports.AttachmentPart, error) {
	files, err := k.convert(ctx, files)
	if err != nil {
		return nil, err
	}
	limits := k.limits()
	// The sizes and the count first: an oversized file is never opened.
	if err := checkFiles(limits, files); err != nil {
		return nil, err
	}
	docs, err := k.inspect(ctx, limits, files)
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	parts, err := Add(ctx, k.blobs, limits, nil, files...)
	if err != nil {
		return nil, err
	}
	for i, p := range parts {
		if docs[i].pages > 0 {
			p.Pages = docs[i].pages
		}
		if docs[i].textBytes > 0 {
			p.TextBytes = docs[i].textBytes
		}
		parts[i] = p
		h := k.held[p.ID]
		if h == nil {
			h = &holding{}
			k.held[p.ID] = h
		}
		if t := h.part.Transcript; t != nil {
			// The same bytes registered again keep their transcript.
			p.Transcript, p.Duration, p.TextBytes = t, h.part.Duration, h.part.TextBytes
			parts[i] = p
		}
		h.part = p
		h.regs = append(h.regs, &registration{name: p.Name})
	}
	return parts, nil
}

// Held returns the parts of the registered attachments among ids, in that
// order; an id registered by no one is skipped. The interface checks a file
// to attach against the attachments its message already holds.
func (k *Keeper) Held(ids []string) []ports.AttachmentPart {
	k.mu.Lock()
	defer k.mu.Unlock()
	parts := make([]ports.AttachmentPart, 0, len(ids))
	for _, id := range ids {
		if h := k.held[id]; h != nil {
			parts = append(parts, h.named(h.regs[0].name))
		}
	}
	return parts
}

// Unregister ends the first registration of id under name: the user
// removed that file before sending. Once no one holds the bytes, their blob
// is deleted unless a saved message references it; a registration in a
// message being sent is marked removed and ends with its Release. An id or
// a name registered by no one is a no-op. A failure of a store is returned
// as is.
func (k *Keeper) Unregister(ctx context.Context, id, name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	h := k.held[id]
	if h == nil {
		return nil
	}
	if i := h.find(name, func(r *registration) bool { return !r.claimed }); i >= 0 {
		h.drop(i)
	} else if i := h.find(name, func(r *registration) bool { return !r.removed }); i >= 0 {
		h.regs[i].removed = true
		return nil
	}
	if len(h.regs) > 0 {
		return nil
	}
	k.forget(id)
	referenced, err := k.referenced(ctx)
	if err != nil {
		return err
	}
	return k.delete(ctx, k.unreferenced(referenced, append(derivedOf(h), id)...))
}

// derivedOf lists the derived blobs of a holding: its summary, its
// transcript.
func derivedOf(h *holding) []string {
	var out []string
	if h.summary != nil && h.summary.ID != "" {
		out = append(out, h.summary.ID)
	}
	if t := h.part.Transcript; t != nil && t.ID != "" {
		out = append(out, t.ID)
	}
	return out
}

// unreferenced keeps the ids no saved message references and no one holds.
func (k *Keeper) unreferenced(referenced map[string]bool, ids ...string) []string {
	return slices.DeleteFunc(ids, func(id string) bool { return referenced[id] || k.isHeld(id) })
}

// Claim returns the parts of registered attachments for a message, in the
// order of refs, each under its file name, and checks the message against
// the limits (CheckMessage). Each ref claims one registration of its id
// under its name, so the same bytes attached as two files, or sent by two
// messages at once, keep the name of each. An id, or a name, registered by
// no one (or already claimed) is attachment.not_found. The attachments
// stay held until Release.
func (k *Keeper) Claim(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	parts := make([]ports.AttachmentPart, 0, len(refs))
	var claimed []*registration
	undo := func() {
		for _, r := range claimed {
			r.claimed = false
		}
	}
	for _, ref := range refs {
		h := k.held[ref.ID]
		i := -1
		if h != nil {
			i = h.find(ref.Name, func(r *registration) bool { return !r.claimed && !r.removed })
		}
		if i < 0 {
			undo()
			return nil, fmt.Errorf("attachment: %w", errcode.New(errcode.AttachmentNotFound, "id", ref.ID))
		}
		part, err := h.chosen(ref)
		if err != nil {
			undo()
			return nil, err
		}
		h.regs[i].claimed = true
		claimed = append(claimed, h.regs[i])
		parts = append(parts, part)
	}
	if err := CheckMessage(k.limits(), parts); err != nil {
		undo()
		return nil, err
	}
	return parts, nil
}

// Peek returns the parts of registered attachments as Claim would, with
// the user's choice for a text over the budget, without claiming them: the
// composer estimates the message to come (E17-15). An id or a name
// registered by no one is attachment.not_found; a summary not made yet is
// attachment.summary_missing, a transcript not made yet
// attachment.transcript_missing.
func (k *Keeper) Peek(refs []ports.AttachmentRef) ([]ports.AttachmentPart, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	parts := make([]ports.AttachmentPart, 0, len(refs))
	for _, ref := range refs {
		h, err := k.registered(ref)
		if err != nil {
			return nil, err
		}
		part, err := h.chosen(ref)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

// chosen is the part of a ref with the user's choice for a text over the
// budget: its head (the lines are settled before sending), or the summary
// made of these bytes, attachment.summary_missing when there is none. An
// audio or a video not transcribed yet is attachment.transcript_missing.
func (h *holding) chosen(ref ports.AttachmentRef) (ports.AttachmentPart, error) {
	p := h.named(ref.Name)
	if IsTranscribed(p.Kind) && p.Transcript == nil {
		return p, refuse(errcode.AttachmentTranscriptMissing, "name", ref.Name)
	}
	switch ref.Overflow {
	case "":
	case ports.OverflowTruncate:
		p.Derived = &ports.AttachmentDerived{Mode: ports.DerivedTruncated}
	case ports.OverflowSummarize:
		if h.summary == nil {
			return p, refuse(errcode.AttachmentSummaryMissing, "name", ref.Name)
		}
		d := *h.summary
		p.Derived = &d
	default:
		return p, refuse(errcode.CommandInvalidArguments)
	}
	return p, nil
}

// Release ends a Claim. saved: the message referencing refs is saved, so
// the registrations are spent and the database holds the references;
// otherwise (refused, not saved) they stay registered, for the user to send
// again or remove. A registration the user removed while it was claimed
// ends here; once no one holds the bytes of a message not saved, their
// blob is deleted unless a saved message references it; a failure to
// delete it leaves it to the startup sweep.
func (k *Keeper) Release(ctx context.Context, refs []ports.AttachmentRef, saved bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var abandoned []string
	for _, ref := range refs {
		abandoned = append(abandoned, k.release(ref, saved)...)
	}
	if len(abandoned) == 0 {
		return
	}
	referenced, err := k.referenced(ctx)
	if err != nil {
		return
	}
	_ = k.delete(ctx, k.unreferenced(referenced, abandoned...))
}

// release ends the claim of one ref, and returns the blobs it leaves
// unheld that a saved message may not reference: the bytes of a message
// not saved, and a summary.
func (k *Keeper) release(ref ports.AttachmentRef, saved bool) []string {
	h := k.held[ref.ID]
	if h == nil {
		return nil
	}
	i := h.find(ref.Name, func(r *registration) bool { return r.claimed })
	if i < 0 {
		return nil
	}
	if saved || h.regs[i].removed {
		h.drop(i)
	} else {
		h.regs[i].claimed = false
	}
	if len(h.regs) > 0 {
		return nil
	}
	k.forget(ref.ID)
	if saved {
		return derivedOf(h)
	}
	return append(derivedOf(h), ref.ID)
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
	if k.onConvDeleted != nil {
		k.onConvDeleted(context.WithoutCancel(ctx), id)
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
		if !h.claimed() {
			k.forget(id)
			unsent = append(unsent, append(derivedOf(h), id)...)
		}
	}
	return k.delete(ctx, k.unreferenced(referenced, unsent...))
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

// isHeld tells whether a registration holds a blob: its bytes, or a
// summary or a transcript made of them.
func (k *Keeper) isHeld(id string) bool {
	if k.held[id] != nil {
		return true
	}
	for _, h := range k.held {
		if slices.Contains(derivedOf(h), id) {
			return true
		}
	}
	return false
}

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
			continue
		}
		if k.onDelete != nil {
			k.onDelete(blob)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("attachment: %w", errors.Join(errs...))
	}
	return nil
}
