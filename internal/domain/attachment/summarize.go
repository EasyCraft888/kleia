package attachment

import (
	"context"
	"errors"
	"fmt"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Summary is a summary made of a text: its text and the number of chunks
// it was made from.
type Summary struct {
	Text   string
	Chunks int
}

// SummarizeFunc makes the summary of a decoded text; it runs outside the
// Keeper's lock, and stops when ctx is cancelled.
type SummarizeFunc func(ctx context.Context, text string) (Summary, error)

// registered returns the holding of a ref the user has not removed, or
// attachment.not_found. Called under the lock.
func (k *Keeper) registered(ref ports.AttachmentRef) (*holding, error) {
	h := k.held[ref.ID]
	if h == nil || h.find(ref.Name, func(r *registration) bool { return !r.removed }) < 0 {
		return nil, refuse(errcode.AttachmentNotFound, "id", ref.ID)
	}
	return h, nil
}

// Text returns the text of a registered document attachment, decoded or
// extracted (ReadDocument): the interface estimates its summary from it.
// An attachment registered by no one is attachment.not_found, one that is
// not a document attachment.binary.
func (k *Keeper) Text(ctx context.Context, ref ports.AttachmentRef) (string, error) {
	k.mu.Lock()
	h, err := k.registered(ref)
	var part ports.AttachmentPart
	if err == nil {
		part = h.part
	}
	k.mu.Unlock()
	if err != nil {
		return "", err
	}
	return k.decode(ctx, part, ref.Name)
}

func (k *Keeper) decode(ctx context.Context, part ports.AttachmentPart, name string) (string, error) {
	if !IsDocument(part.Kind) {
		return "", refuse(errcode.AttachmentBinary, "name", name)
	}
	part.Name = name
	doc, err := ReadPart(ctx, k.get, k.extractor, k.limits(), part)
	return doc.Text, err
}

// get reads a blob; a missing one is attachment.not_found.
func (k *Keeper) get(ctx context.Context, id string) ([]byte, error) {
	data, err := k.blobs.Get(ctx, id)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return nil, fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentNotFound, err, "id", id))
	}
	if err != nil {
		return nil, fmt.Errorf("attachment: %w", err)
	}
	return data, nil
}

// Summarize makes, with fn, the summary of a registered text attachment
// and stores it as a blob of its own, derived from the bytes and held with
// them: a message that sends the attachment as its summary (Claim, with
// ports.OverflowSummarize) references it. A summary already made of these
// bytes is returned as is, and so is one a saved message sent
// (ConversationStore.SavedSummary): nothing is summarized, nor billed,
// twice. The lock is not held
// while fn runs; an attachment the user removed meanwhile gets no summary,
// and its blob is deleted unless referenced. A failure of fn is
// attachment.summary_failed, a cancellation is returned as is.
func (k *Keeper) Summarize(ctx context.Context, ref ports.AttachmentRef, fn SummarizeFunc) (ports.AttachmentDerived, error) {
	k.mu.Lock()
	h, err := k.registered(ref)
	var part ports.AttachmentPart
	if err == nil {
		part = h.part
		if h.summary != nil {
			d := *h.summary
			k.mu.Unlock()
			return d, nil
		}
	}
	k.mu.Unlock()
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	if d, ok, err := k.saved(ctx, part.ID); err != nil || ok {
		if ok {
			return k.adopt(ref, d), nil
		}
		return ports.AttachmentDerived{}, err
	}
	text, err := k.decode(ctx, part, ref.Name)
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	sum, err := fn(ctx, text)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ports.AttachmentDerived{}, fmt.Errorf("attachment: %w", ctxErr)
	}
	if err != nil {
		return ports.AttachmentDerived{}, fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentSummaryFailed, err, "name", ref.Name))
	}
	return k.keepSummary(ctx, ref, sum)
}

// saved returns the summary a saved message sent of these bytes, while its
// blob is stored.
func (k *Keeper) saved(ctx context.Context, id string) (ports.AttachmentDerived, bool, error) {
	if k.convs == nil {
		return ports.AttachmentDerived{}, false, nil
	}
	d, err := k.convs.SavedSummary(ctx, id)
	if err != nil {
		return ports.AttachmentDerived{}, false, fmt.Errorf("attachment: %w", err)
	}
	if d == nil {
		return ports.AttachmentDerived{}, false, nil
	}
	has, err := k.blobs.Has(ctx, d.ID)
	if err != nil {
		return ports.AttachmentDerived{}, false, fmt.Errorf("attachment: %w", err)
	}
	return *d, has, nil
}

// adopt holds a summary already stored with the registration of ref, unless
// it holds one already.
func (k *Keeper) adopt(ref ports.AttachmentRef, d ports.AttachmentDerived) ports.AttachmentDerived {
	k.mu.Lock()
	defer k.mu.Unlock()
	if h := k.held[ref.ID]; h != nil {
		if h.summary != nil {
			return *h.summary
		}
		h.summary = &d
	}
	return d
}

// keepSummary stores a summary and holds it with the bytes it was made of.
// One made meanwhile by another call is kept instead, and the new blob
// deleted unless held or referenced.
func (k *Keeper) keepSummary(ctx context.Context, ref ports.AttachmentRef, sum Summary) (ports.AttachmentDerived, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	id, err := k.blobs.Put(ctx, []byte(sum.Text))
	if err != nil {
		return ports.AttachmentDerived{}, fmt.Errorf("attachment: %w", err)
	}
	d := ports.AttachmentDerived{Mode: ports.DerivedSummary, ID: id, Chunks: sum.Chunks, Bytes: int64(len(sum.Text))}
	h := k.held[ref.ID]
	if h != nil && h.summary == nil {
		h.summary = &d
		return d, nil
	}
	if h != nil {
		existing := *h.summary
		if existing.ID == id {
			return existing, nil
		}
		referenced, err := k.referenced(ctx)
		if err != nil {
			return existing, nil //nolint:nilerr // the summary held is kept; the new blob is left to the sweep
		}
		_ = k.delete(ctx, k.unreferenced(referenced, id))
		return existing, nil
	}
	// Removed while it was summarized.
	referenced, err := k.referenced(ctx)
	if err != nil {
		return ports.AttachmentDerived{}, err
	}
	if err := k.delete(ctx, k.unreferenced(referenced, id)); err != nil {
		return ports.AttachmentDerived{}, err
	}
	return ports.AttachmentDerived{}, refuse(errcode.AttachmentNotFound, "id", ref.ID)
}
