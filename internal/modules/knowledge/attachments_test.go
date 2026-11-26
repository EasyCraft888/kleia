package knowledge_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// attachment is a document the docFeed hands: its name, its media type,
// its announced size and its bytes, or the failure of their download.
type attachment struct {
	name, mediaType string
	size            int64
	data            string
	err             error
}

// docFeed lists items made of a document, as the email feed lists the
// attachments of the mail, and records the downloads.
type docFeed struct {
	items     []ports.KnowledgeItem
	docs      map[string]attachment
	reads     []string
	downloads []string
}

func (*docFeed) Kind() string { return ports.KnowledgeEmail }

func (f *docFeed) List(context.Context, []ports.KnowledgeScopeSource, []ports.KnowledgeSource) (ports.KnowledgeListing, error) {
	return ports.KnowledgeListing{Items: f.items}, nil
}

func (f *docFeed) Read(_ context.Context, refs []string, each func(string, []ports.KnowledgeSection) error) ([]ports.KnowledgeFeedFailure, error) {
	for _, ref := range refs {
		f.reads = append(f.reads, ref)
		a, ok := f.docs[ref]
		if !ok {
			if err := each(ref, []ports.KnowledgeSection{{Text: "The mail of the attachments."}}); err != nil {
				return nil, err
			}
			continue
		}
		doc := &ports.KnowledgeDocument{Name: a.name, MediaType: a.mediaType, Size: a.size, Bytes: func(context.Context) ([]byte, error) {
			f.downloads = append(f.downloads, ref)
			return []byte(a.data), a.err
		}}
		if err := each(ref, []ports.KnowledgeSection{{Document: doc}}); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

type attachmentEnv struct {
	index  *memIndex
	x      *fakeExtractor
	feed   *docFeed
	limits ports.KnowledgeAttachmentLimits
	ix     *knowledge.Indexer
}

func newAttachmentEnv(t *testing.T, docs map[string]attachment, withExtractor bool) *attachmentEnv {
	t.Helper()
	e := &attachmentEnv{index: newMemIndex(), x: &fakeExtractor{reads: map[string]int{}}, feed: &docFeed{docs: docs}}
	refs := make([]string, 0, len(docs))
	for ref := range docs {
		refs = append(refs, ref)
	}
	slices.Sort(refs)
	meta := ports.KnowledgeMeta{Account: "work", Folders: []string{"INBOX"}, Sender: "bob@example.test", SenderDomain: "example.test"}
	// The mail, then its attachments, as the email feed lists them.
	e.feed.items = append(e.feed.items, ports.KnowledgeItem{Ref: "m:1", Meta: meta})
	for _, ref := range refs {
		e.feed.items = append(e.feed.items, ports.KnowledgeItem{Ref: ref, Meta: meta, Attached: true})
	}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16})
	d := knowledge.Deps{
		Index:            e.index,
		Embedder:         func() (ports.Embedder, error) { return emb, nil },
		Sources:          func() []scope.FileSource { return nil },
		Feeds:            []ports.KnowledgeFeed{e.feed},
		AttachmentLimits: func() ports.KnowledgeAttachmentLimits { return e.limits },
	}
	if withExtractor {
		d.Extractor = e.x
	}
	e.ix = knowledge.New(d)
	return e
}

func (e *attachmentEnv) run(t *testing.T) knowledge.Progress {
	t.Helper()
	e.feed.reads, e.feed.downloads = nil, nil
	if err := e.ix.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e.ix.Progress()
}

// emailText is the text of the chunks of an item.
func (e *attachmentEnv) emailText(ref string) string {
	e.index.mu.Lock()
	defer e.index.mu.Unlock()
	var parts []string
	for _, c := range e.index.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: ref}] {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "|")
}

func codes(p knowledge.Progress) []string {
	out := make([]string, 0, len(p.Failed))
	for _, f := range p.Failed {
		out = append(out, f.Ref+" "+string(f.Code))
	}
	return out
}

// The text of an attachment is read as a document's: through the router
// for a PDF, as it is for a text file; its chunks carry their item's
// metadata and their page.
func TestAttachmentsAreIndexedUnderTheirItem(t *testing.T) {
	e := newAttachmentEnv(t, map[string]attachment{
		"m:1#1": {name: "contract.pdf", mediaType: "application/octet-stream", size: 20, data: "pages:one|the albatross"},
		"m:1#2": {name: "notes", mediaType: "text/plain; charset=utf-8", size: 10, data: "The heron notes."},
	}, true)
	p := e.run(t)
	// A mail with two attachments counts one in its account.
	if p.Accounts[0] != (knowledge.AccountProgress{Kind: "email", Account: "work", Total: 1, Done: 1}) || len(p.Failed) != 0 {
		t.Fatalf("progress %+v", p)
	}
	chunks := e.index.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: "m:1#1"}]
	if len(chunks) != 2 || chunks[1].Text != "the albatross" || chunks[1].Meta.Page != 2 ||
		chunks[1].Meta.Account != "work" || chunks[1].Meta.Sender != "bob@example.test" || !slices.Equal(chunks[1].Meta.Folders, []string{"INBOX"}) {
		t.Errorf("pdf chunks %+v", chunks)
	}
	if !slices.Equal(e.x.types, []string{"application/pdf"}) {
		t.Errorf("the router was given %v", e.x.types)
	}
	if got := e.emailText("m:1#2"); got != "The heron notes." {
		t.Errorf("text %q", got)
	}
	// Indexed, they are not read again.
	if e.run(t); len(e.feed.reads) != 0 {
		t.Errorf("read again: %v", e.feed.reads)
	}
}

// The limits are checked before any download: a type left out and an
// announced size over the limit are never downloaded, bytes over it are
// not indexed; all are counted skipped in their account, never listed.
func TestAttachmentsOverTheLimitsAreNeverDownloaded(t *testing.T) {
	e := newAttachmentEnv(t, map[string]attachment{
		"m:1#1": {name: "scans.pdf", size: 3 << 20, data: "pages:scan"},
		"m:1#2": {name: "minutes.docx", size: 10, data: "text:minutes"},
		"m:1#3": {name: "photo.png", mediaType: "image/png", size: 10, data: "png"},
		"m:1#4": {name: "liar.pdf", size: 10, data: strings.Repeat("x", 2<<20)},
	}, true)
	e.limits = ports.KnowledgeAttachmentLimits{MaxBytes: 1 << 20, Types: []string{"pdf"}}
	p := e.run(t)
	if !slices.Equal(e.feed.downloads, []string{"m:1#4"}) {
		t.Errorf("downloaded %v", e.feed.downloads)
	}
	if p.Accounts[0].Skipped != 4 || p.Accounts[0].Total != 1 || p.Accounts[0].Done != 1 || p.FailedCount != 0 {
		t.Errorf("progress %+v", p)
	}
	if got := e.index.refs(); len(got) != 5 || e.emailText("m:1#1") != "" {
		t.Errorf("index %v", got)
	}
	// The next pass remembers them: counted again, never read.
	p = e.run(t)
	if len(e.feed.reads) != 0 || p.Accounts[0].Skipped != 4 {
		t.Errorf("reads %v, progress %+v", e.feed.reads, p)
	}
	// A change of the limits (Retry) reads them again.
	e.limits = ports.KnowledgeAttachmentLimits{}
	e.ix.Retry()
	p = e.run(t)
	if p.Accounts[0].Skipped != 2 || e.emailText("m:1#2") != "minutes" {
		t.Errorf("progress %+v, index %v", p, e.index.refs())
	}
}

// An attachment no module reads, or whose text cannot be extracted, is
// counted skipped and listed; it is read again only after Retry. A failed
// download is read again at the next pass.
func TestAttachmentsThatFailAreCountedListedAndRemembered(t *testing.T) {
	e := newAttachmentEnv(t, map[string]attachment{
		"m:1#1": {name: "figures.pdf", data: "encrypted"},
		"m:1#2": {name: "slides.pptx", data: "other"},
		"m:1#3": {name: "lost.pdf", err: errors.New("connection reset")},
		"m:1#4": {name: "binary.txt", data: "a\x00b"},
		"m:1#5": {name: "blank.md", data: " \n "},
	}, true)
	p := e.run(t)
	want := []string{
		"m:1#1 " + string(errcode.KnowledgeDocumentEncrypted),
		"m:1#2 " + string(errcode.DocumentAnalysisNotConfigured),
		"m:1#3 " + string(errcode.KnowledgeDocumentUnreadable),
		"m:1#4 " + string(errcode.KnowledgeDocumentUnreadable),
		"m:1#5 " + string(errcode.KnowledgeDocumentNoText),
	}
	if got := codes(p); !slices.Equal(got, want) || p.Accounts[0].Skipped != 5 {
		t.Fatalf("failed %v, progress %+v", got, p)
	}
	p = e.run(t)
	if !slices.Equal(e.feed.reads, []string{"m:1#3"}) || p.Accounts[0].Skipped != 5 || p.FailedCount != 5 {
		t.Errorf("reads %v, progress %+v", e.feed.reads, p)
	}
	e.ix.Retry()
	if e.run(t); len(e.feed.reads) != 5 {
		t.Errorf("after Retry, reads %v", e.feed.reads)
	}
}

// Without a document analysis, a document attachment is not configured;
// a text one is still read.
func TestAttachmentsWithoutTheRouter(t *testing.T) {
	e := newAttachmentEnv(t, map[string]attachment{
		"m:1#1": {name: "contract.pdf", data: "pages:a"},
		"m:1#2": {name: "notes.txt", data: "The heron."},
	}, false)
	p := e.run(t)
	if got := codes(p); !slices.Equal(got, []string{"m:1#1 " + string(errcode.DocumentAnalysisNotConfigured)}) || e.emailText("m:1#2") != "The heron." {
		t.Errorf("failed %v, index %v", got, e.index.refs())
	}
}
