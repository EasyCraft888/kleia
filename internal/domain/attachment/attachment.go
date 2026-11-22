// Package attachment holds the rules of the files the user attaches to a
// message (ADR 0014): the media type is detected from the bytes, the limits
// of the settings are checked, the bytes go to the AttachmentStore and the
// message keeps an AttachmentPart, metadata only. Deleting a conversation
// deletes the blobs no other message references.
package attachment

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The default limits, used when the settings leave one out.
const (
	DefaultMaxFileBytes    int64 = 32 << 20 // 32 MB per file
	DefaultMaxCount              = 10       // files per message
	DefaultMaxMessageBytes int64 = 64 << 20 // 64 MB per message
)

// DefaultLimits returns the limits of a first installation.
func DefaultLimits() ports.AttachmentLimits {
	return ports.AttachmentLimits{
		MaxFileBytes: DefaultMaxFileBytes, MaxCount: DefaultMaxCount, MaxMessageBytes: DefaultMaxMessageBytes,
	}
}

// withDefaults fills the zero fields of l with the defaults.
func withDefaults(l ports.AttachmentLimits) ports.AttachmentLimits {
	d := DefaultLimits()
	if l.MaxFileBytes <= 0 {
		l.MaxFileBytes = d.MaxFileBytes
	}
	if l.MaxCount <= 0 {
		l.MaxCount = d.MaxCount
	}
	if l.MaxMessageBytes <= 0 {
		l.MaxMessageBytes = d.MaxMessageBytes
	}
	return l
}

// File is a file the user attaches: its original name and its bytes.
type File struct {
	Name string
	Data []byte
}

// Add checks the files the user attaches to a message, then stores their
// bytes and returns their parts. accepted are the attachments the message
// already holds: the count and the total size include them. Every check
// happens before anything is stored, so a refusal stores nothing:
//   - a file over the per-file limit is attachment.too_large;
//   - a content of none of the kinds Kleia takes is
//     attachment.unsupported_type;
//   - more files than the limit is attachment.too_many;
//   - a total over the per-message limit is attachment.message_too_large.
func Add(ctx context.Context, store ports.AttachmentStore, limits ports.AttachmentLimits, accepted []ports.AttachmentPart, files ...File) ([]ports.AttachmentPart, error) {
	limits = withDefaults(limits)
	parts := make([]ports.AttachmentPart, 0, len(files))
	for _, f := range files {
		size := int64(len(f.Data))
		if size > limits.MaxFileBytes {
			return nil, refuse(errcode.AttachmentTooLarge, "name", f.Name, "size", itoa(size), "limit", itoa(limits.MaxFileBytes))
		}
		mediaType, kind, ok := Detect(f.Data)
		if !ok {
			return nil, refuse(errcode.AttachmentUnsupportedType, "name", f.Name, "mediaType", mediaType)
		}
		parts = append(parts, ports.AttachmentPart{Name: f.Name, MediaType: mediaType, Size: size, Kind: kind})
	}
	if err := CheckMessage(limits, append(slices.Clone(accepted), parts...)); err != nil {
		return nil, err
	}
	for i, f := range files {
		id, err := store.Put(ctx, f.Data)
		if err != nil {
			// The blobs already put are unreferenced: the startup sweep
			// (E17-2) removes them.
			return nil, fmt.Errorf("attachment: %w", err)
		}
		parts[i].ID = id
	}
	return parts, nil
}

// CheckMessage checks the attachments of one message against the limits:
// their number (attachment.too_many) and their total size
// (attachment.message_too_large), then each one's size
// (attachment.too_large).
func CheckMessage(limits ports.AttachmentLimits, parts []ports.AttachmentPart) error {
	limits = withDefaults(limits)
	if len(parts) > limits.MaxCount {
		return refuse(errcode.AttachmentTooMany, "count", strconv.Itoa(len(parts)), "limit", strconv.Itoa(limits.MaxCount))
	}
	var total int64
	for _, p := range parts {
		if p.Size > limits.MaxFileBytes {
			return refuse(errcode.AttachmentTooLarge, "name", p.Name, "size", itoa(p.Size), "limit", itoa(limits.MaxFileBytes))
		}
		total += p.Size
	}
	if total > limits.MaxMessageBytes {
		return refuse(errcode.AttachmentMessageTooLarge, "size", itoa(total), "limit", itoa(limits.MaxMessageBytes))
	}
	return nil
}

// DeleteConversation deletes a conversation, then the blobs of its
// attachments that no remaining message references. An unknown conversation
// is conversation.not_found; a failure of a store is returned as is, for the
// boundary to classify. A blob that cannot be deleted is reported after the
// conversation is gone; the others are deleted all the same.
//
// Invariant, not yet enforced: between Add returning (the blob is put) and
// the Save of the message that references it, the blob is referenced by no
// message. A conversation deleted in that window can remove a blob a new
// message is about to reference (the same bytes, attached elsewhere). The
// remedy, wired in E17-2 with the send flow: one domain-level lock covering
// add→save and delete→blob removal, and a startup sweep of the unreferenced
// blobs (AttachmentStore.List) with a grace period.
func DeleteConversation(ctx context.Context, convs ports.ConversationStore, blobs ports.AttachmentStore, id ports.ConversationID) error {
	orphans, err := convs.Delete(ctx, id)
	if errors.Is(err, ports.ErrConversationNotFound) {
		return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.ConversationNotFound, err, "id", string(id)))
	}
	if err != nil {
		return fmt.Errorf("attachment: %w", err)
	}
	var errs []error
	for _, blob := range orphans {
		if err := blobs.Delete(ctx, blob); err != nil {
			errs = append(errs, fmt.Errorf("attachment %s: %w", blob, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("attachment: %w", errors.Join(errs...))
	}
	return nil
}

// refuse is a refusal with its error code and parameters.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("attachment: %w", errcode.New(code, params...))
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
