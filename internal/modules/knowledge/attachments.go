package knowledge

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Documents a feed hands for its items (E24-6, ADR 0068 § Attachments):
// the attachments of the indexed mail. Their text is read as the text of a
// document of an indexed folder (documents.go): through the router, within
// the same limit of extracted text, with the same failures; their chunks
// carry their item's metadata (their mail's).

// skippedMark prefixes the fingerprint of an item whose document was
// skipped: the index records it with no chunk, so the next pass lists it
// again, and its fingerprint is never the item's, so the pass reads it
// again unless it remembers why it was skipped (documentPass.failures):
// after a restart, or Retry.
const skippedMark = "skipped:"

// attachmentLimits are the limits of the documents of the feeds for a
// pass.
func (ix *Indexer) attachmentLimits() ports.KnowledgeAttachmentLimits {
	if ix.deps.AttachmentLimits == nil {
		return ports.KnowledgeAttachmentLimits{}.WithDefaults()
	}
	return ix.deps.AttachmentLimits().WithDefaults()
}

// documentOf is the document of an item's sections, if it is one.
func documentOf(sections []ports.KnowledgeSection) *ports.KnowledgeDocument {
	for _, s := range sections {
		if s.Document != nil {
			return s.Document
		}
	}
	return nil
}

// skipped is the reason the document of an item listed with its
// fingerprint was skipped, if the pass remembers one.
func (d *documentPass) skipped(ref, fingerprint string) (failure, bool) {
	known, ok := d.failures[ref]
	return known, ok && known.fingerprint == fingerprint
}

// attachment indexes the document a feed handed for an item, its chunks
// carrying meta (the item's) and their page or chapter. Its type and its
// announced size are checked before its bytes are asked for, then their
// size. One that cannot be indexed is skipped: skipped is told why, the
// pass remembers it unless its download failed, and the index records the
// item with no chunk under the skipped mark. An error is a failure of the
// pass: the module of the router, the embedder or the index.
func (ix *Indexer) attachment(ctx context.Context, d *documentPass, src ports.KnowledgeSource, doc ports.KnowledgeDocument,
	meta ports.KnowledgeMeta, skipped func(failure),
) error {
	skip := func(f failure, remember bool) error {
		f.fingerprint, f.why.Ref = src.Fingerprint, src.Ref
		if remember {
			d.failures[src.Ref] = f
		}
		skipped(f)
		return ix.store(ctx, ports.KnowledgeSource{KnowledgeRef: src.KnowledgeRef, Fingerprint: skippedMark + src.Fingerprint}, nil)
	}
	tooLarge := failure{quiet: true, why: NotIndexed{Code: errcode.KnowledgeDocumentTooLarge, Params: mibParam(d.attachments.MaxBytes)}}
	ext := typeOf(doc)
	switch {
	case !slices.Contains(d.attachments.Types, ext):
		return skip(failure{quiet: true}, true)
	case doc.Size > d.attachments.MaxBytes:
		return skip(tooLarge, true)
	}
	data, err := doc.Bytes(ctx)
	switch {
	case err != nil && ctx.Err() != nil:
		return fmt.Errorf("knowledge: read %s: %w", src.Ref, ctx.Err())
	case err != nil:
		return skip(failure{why: NotIndexed{Code: errcode.KnowledgeDocumentUnreadable}}, false)
	case int64(len(data)) > d.attachments.MaxBytes:
		return skip(tooLarge, true)
	}
	var chunks []ports.KnowledgeChunk
	var why *NotIndexed
	if mediaType, ok := ports.KnowledgeDocumentType(ext); ok {
		chunks, why, err = ix.extract(ctx, d, src.Ref, data, mediaType)
	} else {
		chunks, why, err = ix.plainText(ctx, d, src.Ref, data)
	}
	if err != nil {
		return err
	}
	if why != nil {
		// A busy toolkit is not remembered: tried again at the next pass.
		return skip(failure{why: *why}, why.Code != errcode.SettingsProviderBusy)
	}
	for i := range chunks {
		page, chapter := chunks[i].Meta.Page, chunks[i].Meta.Chapter
		chunks[i].Meta = meta
		chunks[i].Meta.Page, chunks[i].Meta.Chapter = page, chapter
	}
	delete(d.failures, src.Ref)
	return ix.store(ctx, src, chunks)
}

// typeOf is the type of a document: the extension of its name, else the
// extension of its media type; "" when neither is one the index reads.
func typeOf(doc ports.KnowledgeDocument) string {
	if ext := extOf(doc.Name); ext != "" {
		return ext
	}
	mediaType, _, _ := strings.Cut(doc.MediaType, ";")
	ext, _ := ports.KnowledgeTypeOfMedia(strings.ToLower(strings.TrimSpace(mediaType)))
	return ext
}

// plainText embeds a document of a plain-text format, read as it is, as a
// text file is: UTF-8, within the limit of extracted text.
func (ix *Indexer) plainText(ctx context.Context, d *documentPass, ref string, data []byte) ([]ports.KnowledgeChunk, *NotIndexed, error) {
	switch {
	case !utf8.Valid(data) || slices.Contains(data, 0):
		return nil, &NotIndexed{Ref: ref, Code: errcode.KnowledgeDocumentUnreadable}, nil
	case int64(len(data)) > d.limits.MaxText:
		return nil, &NotIndexed{Ref: ref, Code: errcode.KnowledgeDocumentTooLarge, Params: mibParam(d.limits.MaxText)}, nil
	}
	texts := Chunk(string(data))
	if len(texts) == 0 {
		return nil, &NotIndexed{Ref: ref, Code: errcode.KnowledgeDocumentNoText}, nil
	}
	chunks, err := ix.embed(ctx, d.emb, texts)
	if err == nil {
		err = ctx.Err() // what the old settings produced is not stored
	}
	if err != nil {
		return nil, nil, fmt.Errorf("knowledge: %s: %w", ref, err)
	}
	return chunks, nil, nil
}
