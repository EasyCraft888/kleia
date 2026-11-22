package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Blobs reads the bytes of an attachment (ports.AttachmentStore).
type Blobs interface {
	Get(ctx context.Context, id string) ([]byte, error)
}

// WithBlobs gives the agent the attachment store: before each model call,
// it turns the attachments of the messages into what the model reads.
func WithBlobs(b Blobs) Option {
	return func(a *Agent) { a.blobs = b }
}

// resolver turns attachments into the parts a provider adapter takes, for
// one Send: a blob is read once however many turns the loop makes.
type resolver struct {
	blobs Blobs
	cache map[string][]byte
	// missing names the earlier attachments whose blob is gone; told: the
	// user was told, once per Send.
	missing []string
	told    bool
}

func newResolver(b Blobs) *resolver { return &resolver{blobs: b, cache: map[string][]byte{}} }

// part resolves one part; anything but an attachment is returned as is. An
// image becomes an ImagePart with its bytes (E17-8 adds downscaling and the
// file-name label). Kleia gives no other kind to a model yet: it fails with
// attachment.kind_not_supported (E17-9 to E17-11 add them, per kind), never
// dropped silently. A blob no longer stored is attachment.not_found.
func (r *resolver) part(ctx context.Context, p ports.Part) (ports.Part, error) {
	att, ok := p.(ports.AttachmentPart)
	if !ok {
		return p, nil
	}
	if att.Kind != ports.AttachmentImage {
		return nil, fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentKindNotSupported, "kind", string(att.Kind), "name", att.Name))
	}
	data, err := r.bytes(ctx, att.ID)
	if err != nil {
		return nil, err
	}
	return ports.ImagePart{MediaType: att.MediaType, Data: data}, nil
}

func (r *resolver) bytes(ctx context.Context, id string) ([]byte, error) {
	if data, ok := r.cache[id]; ok {
		return data, nil
	}
	if r.blobs == nil {
		return nil, fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentNotFound, "id", id))
	}
	data, err := r.blobs.Get(ctx, id)
	if errors.Is(err, ports.ErrAttachmentNotFound) {
		return nil, fmt.Errorf("agent : %w", errcode.Wrap(errcode.AttachmentNotFound, err, "id", id))
	}
	if err != nil {
		return nil, fmt.Errorf("agent : attachment %s : %w", id, err)
	}
	r.cache[id] = data
	return data, nil
}

// parts resolves the parts of a message, in their order.
func (r *resolver) parts(ctx context.Context, parts []ports.Part) ([]ports.Part, error) {
	out := make([]ports.Part, len(parts))
	for i, p := range parts {
		resolved, err := r.part(ctx, p)
		if err != nil {
			return nil, err
		}
		out[i] = resolved
	}
	return out, nil
}

// Missing is the text the model reads in place of an earlier attachment
// whose bytes are no longer stored.
func Missing(name string) string {
	return fmt.Sprintf("[attachment: %s — no longer available]", name)
}

// messages resolves, in a copy, the attachments of the messages of a
// request; the messages of the conversation keep their AttachmentParts. The
// new message was resolved before it was added, so a blob missing here is
// an earlier one: the model reads its placeholder (Missing) and the name
// is kept for the notice.
func (r *resolver) messages(ctx context.Context, msgs []ports.Message) ([]ports.Message, error) {
	out := make([]ports.Message, len(msgs))
	for i, m := range msgs {
		parts := make([]ports.Part, len(m.Parts))
		for j, p := range m.Parts {
			resolved, err := r.part(ctx, p)
			if coded, ok := errcode.As(err); ok && coded.Code == errcode.AttachmentNotFound {
				name := p.(ports.AttachmentPart).Name
				if !slices.Contains(r.missing, name) {
					r.missing = append(r.missing, name)
				}
				// On its own line: adapters join the text parts of a message.
				resolved, err = ports.TextPart{Text: "\n" + Missing(name) + "\n"}, nil
			}
			if err != nil {
				return nil, err
			}
			parts[j] = resolved
		}
		m.Parts = parts
		out[i] = m
	}
	return out, nil
}

// notice tells, once per Send, which earlier attachments are gone.
func (r *resolver) notice() (Notice, bool) {
	if r.told || len(r.missing) == 0 {
		return Notice{}, false
	}
	r.told = true
	return Notice{Code: errcode.AttachmentMissingOmitted, Params: map[string]string{"names": strings.Join(r.missing, ", ")}}, true
}
