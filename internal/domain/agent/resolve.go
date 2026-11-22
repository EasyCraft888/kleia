package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Blobs reads the bytes of an attachment (ports.AttachmentStore).
type Blobs interface {
	Get(ctx context.Context, id string) ([]byte, error)
	Has(ctx context.Context, id string) (bool, error)
}

// WithBlobs gives the agent the attachment store: before each model call,
// it turns the attachments of the messages into what the model reads.
func WithBlobs(b Blobs) Option {
	return func(a *Agent) { a.blobs = b }
}

// WithImageCache keeps the images prepared for the model across Sends: the
// history is resolved on every request, an image is prepared once.
func WithImageCache(c *ImageCache) Option {
	return func(a *Agent) { a.images = c }
}

// WithAttachmentLimits gives the agent the attachment limits of the
// settings: the text budget of a text attachment (E17-9). Without it, the
// defaults apply.
func WithAttachmentLimits(l ports.AttachmentLimits) Option {
	return func(a *Agent) { a.limits = l }
}

// resolver turns attachments into the parts a provider adapter takes, for
// one Send: an image is prepared once however many turns the loop makes.
type resolver struct {
	blobs  Blobs
	caps   ports.Capabilities
	model  string
	limits imageprep.Limits
	images *ImageCache
	// budget is the text budget of one text attachment for this model.
	budget int64
	// texts are the documents read during this Send, by blob.
	texts map[string]attachment.Document
	// attLimits are the attachment limits: the rows of a sheet.
	attLimits ports.AttachmentLimits
	// present are the blobs known to be stored during this Send.
	present map[string]bool
	// prepared are the images prepared during this Send, whatever the
	// shared cache keeps: an image is prepared once per Send at most.
	prepared map[imageKey]ports.ImagePart
	// missing names the earlier attachments whose blob is gone; told: the
	// user was told, once per Send.
	missing []string
	told    bool
	// trimmed names the earlier images left out over the model's limits;
	// trimTold: the user was told, once per Send.
	trimmed  []string
	trimTold bool
	// extractor reads the text of a PDF the model does not read natively.
	extractor ports.TextExtractor
	// pdfs are the PDFs of the request and how the model reads them.
	pdfs pdfPlan
	// offices names the earlier office documents the model gets no text
	// of; officesTold: the user was told, once per Send.
	offices     []string
	officesTold bool
}

// newResolver resolves for a model of these capabilities; images may be
// nil (a cache for this Send only).
func newResolver(b Blobs, caps ports.Capabilities, model string, images *ImageCache, limits ports.AttachmentLimits, x ports.TextExtractor) *resolver {
	if images == nil {
		images = NewImageCache(DefaultImageCacheBytes)
	}
	return &resolver{
		blobs: b, caps: caps, model: model, images: images, extractor: x, pdfs: newPDFPlan(),
		budget: attachment.TextBudget(limits, caps.ContextWindow),
		texts:  map[string]attachment.Document{}, attLimits: limits,
		present: map[string]bool{}, prepared: map[imageKey]ports.ImagePart{},
		limits: imageprep.Limits{MaxSide: caps.MaxImageSide, MaxBytes: caps.MaxImageBytes},
	}
}

// Label is the text the model reads before an image: the file name, for it
// to refer to the image.
func Label(name string) string { return "[image: " + name + "]" }

// part resolves one part; anything but an attachment is returned as is. An
// image becomes its label then an ImagePart, prepared for the model
// (imageprep: downscaled, oriented, re-encoded without metadata); a text
// becomes its content between <file> delimiters (text); a PDF its label
// then a DocumentPart for a model that reads it natively, its extracted
// text, with its page markers, between <file> delimiters otherwise; an
// Office document its text extracted as Markdown, between <file>
// delimiters (E17-11); an audio or a video its transcript, between <file>
// delimiters marking it as one, never its sound (E17-13). Kleia gives no
// other kind to a model: it fails with attachment.kind_not_supported, never
// dropped silently. A blob no longer stored is attachment.not_found.
func (r *resolver) part(ctx context.Context, p ports.Part) ([]ports.Part, error) {
	att, ok := p.(ports.AttachmentPart)
	if !ok {
		return []ports.Part{p}, nil
	}
	switch att.Kind {
	case ports.AttachmentImage:
	case ports.AttachmentPDF:
		if r.pdfs.native(att) {
			return r.document(ctx, att)
		}
		fallthrough
	case ports.AttachmentText, ports.AttachmentOffice, ports.AttachmentAudio, ports.AttachmentVideo:
		text, err := r.text(ctx, att)
		if err != nil {
			return nil, err
		}
		// On its own lines: adapters join the text parts of a message.
		return []ports.Part{ports.TextPart{Text: "\n" + text + "\n"}}, nil
	default:
		return nil, fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentKindNotSupported, "kind", string(att.Kind), "name", att.Name))
	}
	img, err := r.image(ctx, att)
	if err != nil {
		return nil, err
	}
	return []ports.Part{ports.TextPart{Text: Label(att.Name)}, img}, nil
}

// text is what the model reads of a text attachment (ADR 0030): its
// summary when the user chose it; otherwise its content, whole within the
// budget, or its head followed by the truncation marker. An earlier
// message over the budget with no choice (the budget, or the model,
// changed since) gets its head too: the model is always told.
func (r *resolver) text(ctx context.Context, att ports.AttachmentPart) (string, error) {
	if d := att.Derived; d != nil && d.Mode == ports.DerivedSummary {
		data, err := r.bytes(ctx, d.ID)
		if err != nil {
			return "", err
		}
		return attachment.SummaryText(att.Name, string(data), d.Chunks), nil
	}
	doc, err := r.decoded(ctx, att)
	if err != nil {
		return "", err
	}
	text := doc.Text
	whole, cut := attachment.FileText, attachment.TruncatedText
	if attachment.IsTranscribed(att.Kind) {
		whole, cut = attachment.TranscriptText, attachment.TruncatedTranscriptText
	}
	if int64(len(text)) <= r.budget {
		return whole(att.Name, text), nil
	}
	head, kept := attachment.Head(text, r.budget)
	return cut(att.Name, head, kept, attachment.CountLines(text)), nil
}

// decoded returns the text of a document attachment, decoded or
// extracted, or the transcript of an audio or a video, once per Send.
func (r *resolver) decoded(ctx context.Context, att ports.AttachmentPart) (attachment.Document, error) {
	if doc, ok := r.texts[att.ID]; ok {
		return doc, nil
	}
	doc, err := attachment.ReadPart(ctx, r.bytes, r.extractor, r.attLimits, att)
	if err != nil {
		return attachment.Document{}, fmt.Errorf("agent : %w", err)
	}
	r.texts[att.ID] = doc
	return doc, nil
}

// settle applies the text budget to the documents of the new message the
// model reads as text (attachment.Settle): over it, the user's choice is
// required, and the head the model reads is recorded with the message, for
// its card. A PDF the model reads natively is sent whole, whatever was
// chosen.
func (r *resolver) settle(ctx context.Context, parts []ports.Part) ([]ports.Part, error) {
	out := slices.Clone(parts)
	r.pdfs.plan(r.caps, [][]ports.Part{parts})
	for i, p := range out {
		att, ok := p.(ports.AttachmentPart)
		if !ok || !attachment.IsDocument(att.Kind) {
			continue
		}
		if r.pdfs.native(att) {
			att.Derived = nil
			out[i] = att
			continue
		}
		if att.Derived != nil && att.Derived.Mode == ports.DerivedSummary {
			// The summary was made from the capped text: the card still
			// tells which sheets were cut.
			if attachment.IsSpreadsheet(att.MediaType) {
				if doc, err := r.decoded(ctx, att); err == nil {
					att.Sheets = doc.Sheets
					out[i] = att
				}
			}
			continue
		}
		doc, err := r.decoded(ctx, att)
		if err != nil {
			return nil, err
		}
		settled, err := attachment.Settle(att, doc.Text, r.budget)
		if err != nil {
			return nil, fmt.Errorf("agent : %w", err)
		}
		// The card tells which sheets the model read the first rows of.
		settled.Sheets = doc.Sheets
		out[i] = settled
	}
	return out, nil
}

// image returns an image attachment prepared for the model: from the cache
// while its blob is stored, prepared from its bytes otherwise. The bytes of
// the blob are not kept.
func (r *resolver) image(ctx context.Context, att ports.AttachmentPart) (ports.ImagePart, error) {
	key := imageKey{id: att.ID, limits: r.limits}
	if img, ok := r.prepared[key]; ok {
		return img, nil
	}
	if img, ok := r.images.get(key); ok {
		if err := r.stored(ctx, att.ID); err != nil {
			return ports.ImagePart{}, err
		}
		r.prepared[key] = img
		return img, nil
	}
	data, err := r.bytes(ctx, att.ID)
	if err != nil {
		return ports.ImagePart{}, err
	}
	prepared, err := imageprep.Prepare(data, r.limits)
	var tooLarge *imageprep.TooLargeError
	switch {
	case errors.As(err, &tooLarge):
		return ports.ImagePart{}, fmt.Errorf("agent : %w", errcode.Wrap(errcode.AttachmentImageTooLarge, err,
			"name", att.Name, "width", strconv.Itoa(tooLarge.Width), "height", strconv.Itoa(tooLarge.Height)))
	case err != nil:
		return ports.ImagePart{}, fmt.Errorf("agent : %w", errcode.Wrap(errcode.AttachmentImageUnreadable, err, "name", att.Name))
	}
	img := ports.ImagePart{MediaType: prepared.MediaType, Data: prepared.Data}
	r.images.put(key, img)
	r.prepared[key] = img
	return img, nil
}

// stored checks, once per Send, that the blob of a cached image is still
// stored: an attachment deleted since is not sent from the cache.
func (r *resolver) stored(ctx context.Context, id string) error {
	if r.present[id] {
		return nil
	}
	if r.blobs == nil {
		return fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentNotFound, "id", id))
	}
	has, err := r.blobs.Has(ctx, id)
	if err != nil {
		return fmt.Errorf("agent : attachment %s : %w", id, err)
	}
	if !has {
		return fmt.Errorf("agent : %w", errcode.New(errcode.AttachmentNotFound, "id", id))
	}
	r.present[id] = true
	return nil
}

func (r *resolver) bytes(ctx context.Context, id string) ([]byte, error) {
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
	r.present[id] = true
	return data, nil
}

// parts resolves the parts of a message, in their order.
func (r *resolver) parts(ctx context.Context, parts []ports.Part) ([]ports.Part, error) {
	out := make([]ports.Part, 0, len(parts))
	for _, p := range parts {
		resolved, err := r.part(ctx, p)
		if err != nil {
			return nil, err
		}
		out = append(out, resolved...)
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
// is kept for the notice. The oldest images over the model's limits are
// left out (trim).
func (r *resolver) messages(ctx context.Context, msgs []ports.Message) ([]ports.Message, error) {
	all := make([][]ports.Part, len(msgs))
	for i, m := range msgs {
		all[i] = m.Parts
	}
	r.pdfs.plan(r.caps, all)
	resolved := make([][]resolvedPart, len(msgs))
	for i, m := range msgs {
		resolved[i] = make([]resolvedPart, 0, len(m.Parts))
		for _, p := range m.Parts {
			rp, err := r.resolve(ctx, p)
			if err != nil {
				return nil, err
			}
			resolved[i] = append(resolved[i], rp)
		}
	}
	for _, name := range trim(resolved, r.caps) {
		if !slices.Contains(r.trimmed, name) {
			r.trimmed = append(r.trimmed, name)
		}
	}
	out := make([]ports.Message, len(msgs))
	for i, m := range msgs {
		parts := make([]ports.Part, 0, len(m.Parts))
		for _, rp := range resolved[i] {
			parts = append(parts, rp.parts...)
		}
		m.Parts = parts
		out[i] = m
	}
	return out, nil
}

// resolve resolves one part of the history, a missing blob as its
// placeholder.
func (r *resolver) resolve(ctx context.Context, p ports.Part) (resolvedPart, error) {
	parts, err := r.part(ctx, p)
	if coded, ok := errcode.As(err); ok && coded.Code == errcode.AttachmentNotFound {
		name := p.(ports.AttachmentPart).Name
		if !slices.Contains(r.missing, name) {
			r.missing = append(r.missing, name)
		}
		// On its own line: adapters join the text parts of a message.
		return resolvedPart{parts: []ports.Part{ports.TextPart{Text: "\n" + Missing(name) + "\n"}}}, nil
	}
	if text, ok := r.unextracted(p, err); ok {
		return resolvedPart{parts: []ports.Part{ports.TextPart{Text: "\n" + text + "\n"}}}, nil
	}
	if err != nil {
		return resolvedPart{}, err
	}
	rp := resolvedPart{parts: parts}
	if img, ok := parts[len(parts)-1].(ports.ImagePart); ok {
		rp.image = &img
		if att, ok := p.(ports.AttachmentPart); ok {
			rp.name = att.Name
		}
	}
	return rp, nil
}

// notices tells, once per Send, which earlier attachments are gone and
// which earlier images were left out.
func (r *resolver) notices() []Notice {
	var out []Notice
	if n, ok := r.notice(); ok {
		out = append(out, n)
	}
	if !r.trimTold && len(r.trimmed) > 0 {
		r.trimTold = true
		out = append(out, trimmedNotice(r.model, r.trimmed))
	}
	out = append(out, r.pdfs.notices(r.model)...)
	if !r.officesTold && len(r.offices) > 0 {
		r.officesTold = true
		out = append(out, Notice{Code: errcode.AttachmentOfficeOmitted, Params: map[string]string{"names": strings.Join(r.offices, ", ")}})
	}
	return out
}

// notice tells, once per Send, which earlier attachments are gone.
func (r *resolver) notice() (Notice, bool) {
	if r.told || len(r.missing) == 0 {
		return Notice{}, false
	}
	r.told = true
	return Notice{Code: errcode.AttachmentMissingOmitted, Params: map[string]string{"names": strings.Join(r.missing, ", ")}}, true
}
