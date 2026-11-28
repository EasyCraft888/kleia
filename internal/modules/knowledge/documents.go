package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Documents of the indexed folders (E25-2, ADR 0066): Kleia ships no
// reader, their text comes out of the document analysis router (ADR 0057),
// Deps.Extractor.

// Defaults of the limits of an indexed document, and of the files a
// progress lists as not indexed.
const (
	// DefaultMaxDocumentSize: a larger document is never read nor sent.
	DefaultMaxDocumentSize = 32 << 20
	// DefaultMaxExtractedText: a document whose text is larger is not
	// indexed, not even in part.
	DefaultMaxExtractedText = 4 << 20
	// MaxFailed is the most files Progress.Failed lists; FailedCount counts
	// them all.
	MaxFailed = 100
)

// mediaTypeOf is the media type of a document indexed through the
// extractor (ports.KnowledgeDocumentType); false for any other file.
func mediaTypeOf(path string) (string, bool) {
	return ports.KnowledgeDocumentType(extOf(path))
}

// DocumentLimits are the limits of an indexed document, in bytes (ADR
// 0066): MaxBytes on the file, checked before it is read; MaxText on the
// text that comes out of it. Zero is the default.
type DocumentLimits struct {
	MaxBytes int64
	MaxText  int64
}

func (l DocumentLimits) withDefaults() DocumentLimits {
	if l.MaxBytes <= 0 {
		l.MaxBytes = DefaultMaxDocumentSize
	}
	if l.MaxText <= 0 {
		l.MaxText = DefaultMaxExtractedText
	}
	return l
}

// NotIndexed is a file of the sources a pass could not index, and why: a
// code and its parameters, for the interface to translate.
type NotIndexed struct {
	Ref    string            `json:"ref"`
	Code   errcode.Code      `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// failure is a document that could not be indexed, with the fingerprint
// of its bytes then: it is not sent again while they are unchanged, until
// Retry.
type failure struct {
	fingerprint string
	why         NotIndexed
	// quiet: a document of a feed left out by the limits of the
	// attachments, counted skipped but not listed.
	quiet bool
}

// notIndexed adds a file to the progress, the list bounded by MaxFailed.
func (p *Progress) notIndexed(n NotIndexed) {
	p.FailedCount++
	if len(p.Failed) < MaxFailed {
		p.Failed = append(p.Failed, n)
	}
}

// Retry forgets the documents that could not be indexed and asks for a
// pass (Trigger): the routing table of the document analysis or a consent
// to a module changed, so a document no module read may be read now.
// Otherwise a failed document is tried again only when its bytes change,
// or after a restart.
func (ix *Indexer) Retry() {
	ix.mu.Lock()
	ix.failures = nil
	ix.generation++
	ix.mu.Unlock()
	ix.Trigger()
}

// remembered is the failures a pass starts from, and the generation they
// belong to.
func (ix *Indexer) remembered() (map[string]failure, int) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	out := make(map[string]failure, len(ix.failures))
	for ref, f := range ix.failures {
		out[ref] = f
	}
	return out, ix.generation
}

// remember keeps the failures of a pass, unless Retry forgot them since
// it started.
func (ix *Indexer) remember(failures map[string]failure, generation int, wanted map[string]bool) {
	for ref := range failures {
		if !wanted[ref] {
			delete(failures, ref)
		}
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if ix.generation == generation {
		ix.failures = failures
	}
}

// documentPass is what a pass needs to index the documents.
type documentPass struct {
	emb      ports.Embedder
	limits   DocumentLimits
	failures map[string]failure
	// attachments are the limits of the documents of the feeds.
	attachments ports.KnowledgeAttachmentLimits
}

// document indexes a document of the sources when its bytes changed. A
// document that cannot be indexed is skipped whole, listed in p, and what
// an earlier version left in the index is forgotten. An error is a failure
// of the pass: the module of the router, the embedder or the index.
func (ix *Indexer) document(ctx context.Context, d *documentPass, f file, indexed string, p *Progress) error {
	skip := func(fp string, code errcode.Code, params map[string]string) error {
		why := NotIndexed{Ref: f.ref, Code: code, Params: params}
		if fp != "" {
			d.failures[f.ref] = failure{fingerprint: fp, why: why}
		}
		p.notIndexed(why)
		if indexed == "" {
			return nil
		}
		if err := ix.deps.Index.Forget(ctx, ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: f.ref}); err != nil {
			return fmt.Errorf("knowledge: forget %s: %w", f.ref, err)
		}
		return nil
	}
	// The size first: a document over the limit is never read.
	data, err := readAtMost(f.real, d.limits.MaxBytes)
	switch {
	case errors.Is(err, errTooLarge):
		return skip("", errcode.KnowledgeDocumentTooLarge, mibParam(d.limits.MaxBytes))
	case err != nil:
		return skip("", errcode.KnowledgeDocumentUnreadable, nil)
	}
	sum := sha256.Sum256(data)
	fp := hex.EncodeToString(sum[:])
	if fp == indexed {
		delete(d.failures, f.ref)
		return nil
	}
	if known, ok := d.failures[f.ref]; ok && known.fingerprint == fp {
		p.notIndexed(known.why)
		return nil // forgotten when it failed
	}
	mediaType, _ := mediaTypeOf(f.ref)
	p.Current = f.ref
	ix.set(*p)
	chunks, why, err := ix.extract(ctx, d, f.ref, data, mediaType)
	if err != nil {
		return err
	}
	if why != nil && why.Code == errcode.SettingsProviderBusy {
		return skip("", why.Code, why.Params) // a busy toolkit: tried again at the next pass
	}
	if why != nil {
		return skip(fp, why.Code, why.Params)
	}
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: f.ref}, Fingerprint: fp}
	if err := ix.deps.Index.Upsert(ctx, src, chunks); err != nil {
		return fmt.Errorf("knowledge: store %s: %w", f.ref, err)
	}
	delete(d.failures, f.ref)
	return nil
}

// extract reads the text of a document through the router, within the
// limits of the pass, and embeds it: its chunks, each with where it is (its
// page, its chapter). A document that cannot be indexed has no chunk, but
// why; an error is a failure of the pass: the module of the router, the
// embedder.
func (ix *Indexer) extract(ctx context.Context, d *documentPass, ref string, data []byte, mediaType string) ([]ports.KnowledgeChunk, *NotIndexed, error) {
	notIndexed := func(code errcode.Code, params map[string]string) ([]ports.KnowledgeChunk, *NotIndexed, error) {
		return nil, &NotIndexed{Ref: ref, Code: code, Params: params}, nil
	}
	if ix.deps.Extractor == nil {
		return notIndexed(errcode.DocumentAnalysisNotConfigured, nil)
	}
	text, err := ix.deps.Extractor.Extract(ctx, data, mediaType)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("knowledge: extract %s: %w", ref, ctx.Err())
		}
		code, params, ok := documentFailure(err)
		if !ok {
			return nil, nil, fmt.Errorf("knowledge: extract %s: %w", ref, err)
		}
		return notIndexed(code, params)
	}
	if textSize(text) > d.limits.MaxText {
		return notIndexed(errcode.KnowledgeDocumentTooLarge, mibParam(d.limits.MaxText))
	}
	texts, metas := sections(text)
	if len(texts) == 0 {
		return notIndexed(errcode.KnowledgeDocumentNoText, nil)
	}
	chunks, err := ix.embed(ctx, d.emb, texts)
	if err == nil {
		err = ctx.Err() // what the old settings produced is not stored
	}
	if err != nil {
		return nil, nil, fmt.Errorf("knowledge: %s: %w", ref, err)
	}
	for i := range chunks {
		chunks[i].Meta.Page, chunks[i].Meta.Chapter = metas[i].Page, metas[i].Chapter
	}
	return chunks, nil, nil
}

// documentFailure is the reason a document is skipped, from the failure
// of the router: encrypted, unreadable, no module for its type, over a
// module's own limit, or the Kleia toolkit busy (E45-3: the document is
// tried again at the next pass, never remembered). Any other failure is
// the module's (unreachable, a refused key): false, it stops the pass.
func documentFailure(err error) (errcode.Code, map[string]string, bool) {
	if c, ok := errcode.As(err); ok && (c.Code == errcode.DocumentAnalysisNotConfigured || c.Code == errcode.DocumentAnalysisTooLarge ||
		c.Code == errcode.SettingsProviderBusy) {
		return c.Code, c.Params, true
	}
	switch {
	case errors.Is(err, ports.ErrDocumentEncrypted):
		return errcode.KnowledgeDocumentEncrypted, nil, true
	case errors.Is(err, ports.ErrDocumentUnreadable):
		return errcode.KnowledgeDocumentUnreadable, nil, true
	}
	return "", nil, false
}

// textSize is the length in bytes of the text of a document.
func textSize(t ports.ExtractedText) int64 {
	size := int64(len(t.Text))
	for _, page := range t.Pages {
		size += int64(len(page))
	}
	for _, c := range t.Chapters {
		size += int64(len(c.Title) + len(c.Text))
	}
	return size
}

// sections chunks the text of a document page by page, or chapter by
// chapter for a book — a chunk never spans two pages or two chapters —
// with where each chunk is: its 1-based page, or its chapter's title (ADR
// 0066, 0067); nothing for a document made of neither.
func sections(t ports.ExtractedText) (texts []string, metas []ports.KnowledgeMeta) {
	switch {
	case len(t.Pages) > 0:
		for i, page := range t.Pages {
			for _, c := range Chunk(page) {
				texts = append(texts, c)
				metas = append(metas, ports.KnowledgeMeta{Page: i + 1})
			}
		}
	case len(t.Chapters) > 0:
		for _, chapter := range t.Chapters {
			for _, c := range Chunk(chapter.Text) {
				texts = append(texts, c)
				metas = append(metas, ports.KnowledgeMeta{Chapter: chapter.Title})
			}
		}
	default:
		texts = Chunk(t.Text)
		metas = make([]ports.KnowledgeMeta, len(texts))
	}
	return texts, metas
}

// mibParam is the parameter of a limit, in MiB.
func mibParam(limit int64) map[string]string {
	return map[string]string{"limit": strconv.FormatInt(limit>>20, 10)}
}

// errTooLarge: a file over the limit readAtMost was given.
var errTooLarge = errors.New("knowledge: file over the limit")

// readAtMost reads path whole when it holds at most limit bytes. The size
// is checked on the open file before any read, and the read stops past the
// limit: a file that grows after the check is never read whole.
func readAtMost(path string, limit int64) ([]byte, error) {
	fh, err := os.Open(path) //nolint:gosec // checked by the guard
	if err != nil {
		return nil, fmt.Errorf("knowledge: open: %w", err)
	}
	defer func() { _ = fh.Close() }()
	info, err := fh.Stat()
	if err != nil {
		return nil, fmt.Errorf("knowledge: stat: %w", err)
	}
	if info.Size() > limit {
		return nil, errTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(fh, limit+1))
	if err != nil {
		return nil, fmt.Errorf("knowledge: read: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}
