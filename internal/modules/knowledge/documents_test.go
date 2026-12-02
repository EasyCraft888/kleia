package knowledge_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// fakeExtractor reads the fake documents of these tests: "pages:a|b" is a
// document of two pages, "text:t" a document not made of pages, and
// "chapters:A=a|=b" a book of a chapter "A" and an untitled one,
// "encrypted", "damaged", "empty", "down" (the module unreachable) and
// "big" (over a module's own limit) fail as they say.
type fakeExtractor struct {
	mu    sync.Mutex
	reads map[string]int
	types []string
}

func (x *fakeExtractor) Extract(_ context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	x.mu.Lock()
	x.reads[string(data)]++
	x.types = append(x.types, mediaType)
	x.mu.Unlock()
	s := string(data)
	switch {
	case strings.HasPrefix(s, "pages:"):
		return ports.ExtractedText{Pages: strings.Split(strings.TrimPrefix(s, "pages:"), "|")}, nil
	case strings.HasPrefix(s, "chapters:"):
		var out ports.ExtractedText
		for _, c := range strings.Split(strings.TrimPrefix(s, "chapters:"), "|") {
			title, text, _ := strings.Cut(c, "=")
			out.Chapters = append(out.Chapters, ports.ExtractedChapter{Title: title, Text: text})
		}
		return out, nil
	case strings.HasPrefix(s, "text:"):
		return ports.ExtractedText{Text: strings.TrimPrefix(s, "text:")}, nil
	case strings.HasPrefix(s, "encrypted"):
		return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", ports.ErrDocumentEncrypted)
	case strings.HasPrefix(s, "damaged"):
		return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", ports.ErrDocumentUnreadable)
	case strings.HasPrefix(s, "empty"):
		return ports.ExtractedText{Pages: []string{"", " "}}, nil
	case strings.HasPrefix(s, "big"):
		return ports.ExtractedText{}, errcode.New(errcode.DocumentAnalysisTooLarge, "limit", "50", "unit", "mib")
	case strings.HasPrefix(s, "busy"):
		return ports.ExtractedText{}, errcode.Wrap(errcode.SettingsProviderBusy, errors.New("queue full"), "id", "kleia_toolkit")
	case strings.HasPrefix(s, "down"):
		return ports.ExtractedText{}, errcode.Wrap(errcode.SettingsProviderUnreachable, errors.New("refused"), "id", "toolkit")
	}
	return ports.ExtractedText{}, errcode.New(errcode.DocumentAnalysisNotConfigured, "type", "other")
}

func (x *fakeExtractor) read(data string) int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.reads[data]
}

type docEnv struct {
	root  string
	index *memIndex
	x     *fakeExtractor
	ix    *knowledge.Indexer
}

func newDocEnv(t *testing.T, limits *knowledge.DocumentLimits) *docEnv {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	e := &docEnv{root: root, index: newMemIndex(), x: &fakeExtractor{reads: map[string]int{}}}
	emb := embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16})
	d := knowledge.Deps{
		Index:     e.index,
		Embedder:  func() (ports.Embedder, error) { return emb, nil },
		Sources:   func() []scope.FileSource { return files([]string{root}) },
		Code:      func(err error) errcode.Code { c, _ := errcode.As(err); return c.Code },
		Extractor: e.x,
	}
	if limits != nil {
		d.DocumentLimits = func() knowledge.DocumentLimits { return *limits }
	}
	e.ix = knowledge.New(d)
	return e
}

func (e *docEnv) path(name string) string { return filepath.Join(e.root, name) }

func (e *docEnv) run(t *testing.T) knowledge.Progress {
	t.Helper()
	if err := e.ix.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e.ix.Progress()
}

func (e *docEnv) chunks(name string) []ports.KnowledgeChunk {
	e.index.mu.Lock()
	defer e.index.mu.Unlock()
	return e.index.chunks[ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: e.path(name)}]
}

func failedCodes(p knowledge.Progress) map[string]errcode.Code {
	out := map[string]errcode.Code{}
	for _, f := range p.Failed {
		out[filepath.Base(f.Ref)] = f.Code
	}
	return out
}

func TestDocumentsAreChunkedByPageWithTheirMediaType(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("report.pdf"), "pages:First page.|Second page.")
	write(t, e.path("minutes.docx"), "text:Minutes.")
	write(t, e.path("old.doc"), "text:legacy")
	p := e.run(t)
	if p.FailedCount != 0 || p.Files != 2 || p.Done != 2 {
		t.Fatalf("progress %+v", p)
	}
	c := e.chunks("report.pdf")
	if len(c) != 2 || c[0].Text != "First page." || c[0].Meta.Page != 1 || c[1].Text != "Second page." || c[1].Meta.Page != 2 {
		t.Fatalf("chunks of the PDF %+v", c)
	}
	if c := e.chunks("minutes.docx"); len(c) != 1 || c[0].Meta.Page != 0 {
		t.Fatalf("chunks of the Word document %+v", c)
	}
	types := strings.Join(e.x.types, " ")
	if !strings.Contains(types, "application/pdf") || !strings.Contains(types, "wordprocessingml.document") {
		t.Fatalf("media types %s", types)
	}
}

func TestOpenDocumentFilesAreSentWithTheirMediaType(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("notes.odt"), "text:Notes.")
	write(t, e.path("sales.ODS"), "text:Sales.")
	write(t, e.path("pitch.odp"), "text:Pitch.")
	p := e.run(t)
	if p.FailedCount != 0 || p.Files != 3 || p.Done != 3 {
		t.Fatalf("progress %+v", p)
	}
	types := strings.Join(e.x.types, " ")
	for _, want := range []string{
		"application/vnd.oasis.opendocument.text",
		"application/vnd.oasis.opendocument.spreadsheet",
		"application/vnd.oasis.opendocument.presentation",
	} {
		if !strings.Contains(types, want) {
			t.Fatalf("media types %s, want %s", types, want)
		}
	}
}

// A book is chunked chapter by chapter (ADR 0067): each chunk carries its
// chapter's title, an untitled chapter none; its chapters count toward the
// limit on the extracted text.
func TestBooksAreChunkedByChapter(t *testing.T) {
	e := newDocEnv(t, &knowledge.DocumentLimits{MaxText: 64})
	write(t, e.path("voyage.epub"), "chapters:=Foreword.|Departure=The ship left.|Arrival=They arrived.")
	write(t, e.path("tome.epub"), "chapters:Long="+strings.Repeat("x", 80))
	p := e.run(t)
	if codes := failedCodes(p); len(codes) != 1 || codes["tome.epub"] != errcode.KnowledgeDocumentTooLarge {
		t.Fatalf("not indexed %+v", p.Failed)
	}
	c := e.chunks("voyage.epub")
	if len(c) != 3 || c[0].Meta.Chapter != "" || c[1].Text != "The ship left." || c[1].Meta.Chapter != "Departure" ||
		c[2].Meta.Chapter != "Arrival" || c[2].Meta.Page != 0 {
		t.Fatalf("chunks of the book %+v", c)
	}
	if !strings.Contains(strings.Join(e.x.types, " "), "application/epub+zip") {
		t.Fatalf("media types %v", e.x.types)
	}
}

func TestDocumentsWithoutAnExtractorStayOut(t *testing.T) {
	e := newDocEnv(t, nil)
	e.ix = knowledge.New(knowledge.Deps{
		Index: e.index,
		Embedder: func() (ports.Embedder, error) {
			return embeddertest.New(ports.EmbeddingModel{ID: "fake", Dimensions: 16}), nil
		},
		Sources: func() []scope.FileSource { return files([]string{e.root}) },
	})
	write(t, e.path("report.pdf"), "pages:a")
	if p := e.run(t); p.Files != 0 || p.FailedCount != 0 {
		t.Fatalf("progress %+v", p)
	}
}

func TestEachReasonHasItsCode(t *testing.T) {
	e := newDocEnv(t, &knowledge.DocumentLimits{MaxBytes: 1 << 20, MaxText: 10})
	write(t, e.path("a-locked.pdf"), "encrypted")
	write(t, e.path("b-broken.docx"), "damaged")
	write(t, e.path("c-scan.pdf"), "empty")
	write(t, e.path("d-huge.pdf"), "big")
	write(t, e.path("e-nobody.xlsx"), "nobody")
	write(t, e.path("f-long.pptx"), "text:more than ten bytes of text")
	write(t, e.path("g-heavy.pdf"), "pages:a")
	if err := os.Truncate(e.path("g-heavy.pdf"), 2<<20); err != nil {
		t.Fatal(err)
	}
	write(t, e.path("h-ok.pdf"), "pages:ok")
	p := e.run(t)
	want := map[string]errcode.Code{
		"a-locked.pdf": errcode.KnowledgeDocumentEncrypted, "b-broken.docx": errcode.KnowledgeDocumentUnreadable,
		"c-scan.pdf": errcode.KnowledgeDocumentNoText, "d-huge.pdf": errcode.DocumentAnalysisTooLarge,
		"e-nobody.xlsx": errcode.DocumentAnalysisNotConfigured, "f-long.pptx": errcode.KnowledgeDocumentTooLarge,
		"g-heavy.pdf": errcode.KnowledgeDocumentTooLarge,
	}
	got := failedCodes(p)
	if len(got) != len(want) || p.FailedCount != len(want) || p.Done != 8 || p.State != knowledge.Idle {
		t.Fatalf("progress %+v", p)
	}
	for name, code := range want {
		if got[name] != code {
			t.Errorf("%s: %s, want %s", name, got[name], code)
		}
	}
	for _, f := range p.Failed {
		if filepath.Base(f.Ref) == "g-heavy.pdf" && f.Params["limit"] != "1" {
			t.Errorf("limit of the bytes %v, want 1 (MiB)", f.Params)
		}
	}
	if e.x.read("pages:a") != 0 {
		t.Error("a document over the byte limit was sent to the extractor")
	}
	if refs := e.index.refs(); len(refs) != 1 || refs[0] != e.path("h-ok.pdf") {
		t.Fatalf("indexed %v", refs)
	}
}

func TestAFailedDocumentIsNotRetriedUntilItChangesOrRetry(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("locked.pdf"), "encrypted")
	for range 2 {
		if p := e.run(t); p.FailedCount != 1 || p.Failed[0].Code != errcode.KnowledgeDocumentEncrypted {
			t.Fatalf("progress %+v", p)
		}
	}
	if n := e.x.read("encrypted"); n != 1 {
		t.Fatalf("an unchanged document that failed was read %d times", n)
	}
	// The reader of documents or a consent changed.
	e.ix.Retry()
	e.run(t)
	if n := e.x.read("encrypted"); n != 2 {
		t.Fatalf("after Retry, read %d times, want 2", n)
	}
	// Its bytes changed.
	write(t, e.path("locked.pdf"), "encrypted again")
	e.run(t)
	if n := e.x.read("encrypted again"); n != 1 {
		t.Fatalf("a changed document read %d times, want 1", n)
	}
	// It reads now: no longer listed.
	write(t, e.path("locked.pdf"), "pages:open")
	if p := e.run(t); p.FailedCount != 0 || len(e.chunks("locked.pdf")) != 1 {
		t.Fatalf("progress %+v", p)
	}
}

func TestADocumentThatNoLongerReadsIsForgotten(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("report.pdf"), "pages:a")
	e.run(t)
	write(t, e.path("report.pdf"), "damaged")
	if p := e.run(t); p.FailedCount != 1 || len(e.index.refs()) != 0 {
		t.Fatalf("progress %+v, indexed %v", p, e.index.refs())
	}
}

// A busy toolkit skips the document, lists it, lets the pass go on, and
// does not remember it: the next pass sends it again (E45-3).
func TestABusyToolkitSkipsTheDocumentUntilTheNextPass(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("a.pdf"), "busy")
	write(t, e.path("b.pdf"), "pages:b")
	p := e.run(t)
	if p.FailedCount != 1 || p.Failed[0].Code != errcode.SettingsProviderBusy || len(e.chunks("b.pdf")) != 1 {
		t.Fatalf("progress %+v", p)
	}
	e.run(t)
	if n := e.x.read("busy"); n != 2 {
		t.Fatalf("read %d times, want 2", n)
	}
}

func TestAModuleFailureStopsThePass(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("a.pdf"), "down")
	write(t, e.path("b.pdf"), "pages:b")
	err := e.ix.Run(context.Background())
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnreachable {
		t.Fatalf("error %v", err)
	}
	if p := e.ix.Progress(); p.State != knowledge.Failed || p.Error != errcode.SettingsProviderUnreachable || p.FailedCount != 0 {
		t.Fatalf("progress %+v", p)
	}
	if e.x.read("pages:b") != 0 {
		t.Fatal("the pass went on after the module failed")
	}
	// Not a failure of the document: the next pass sends it again.
	_ = e.ix.Run(context.Background())
	if n := e.x.read("down"); n != 2 {
		t.Fatalf("read %d times, want 2", n)
	}
}

func TestTheListOfFailedFilesIsBounded(t *testing.T) {
	e := newDocEnv(t, nil)
	for i := range knowledge.MaxFailed + 5 {
		write(t, e.path(fmt.Sprintf("locked-%03d.pdf", i)), fmt.Sprintf("encrypted %d", i))
	}
	p := e.run(t)
	if len(p.Failed) != knowledge.MaxFailed || p.FailedCount != knowledge.MaxFailed+5 {
		t.Fatalf("%d listed, %d counted", len(p.Failed), p.FailedCount)
	}
}

func TestDocumentLimitsDefault(t *testing.T) {
	e := newDocEnv(t, nil)
	write(t, e.path("scan.pdf"), "pages:a")
	if err := os.Truncate(e.path("scan.pdf"), knowledge.DefaultMaxDocumentSize+1); err != nil {
		t.Fatal(err)
	}
	p := e.run(t)
	if p.FailedCount != 1 || p.Failed[0].Params["limit"] != "32" {
		t.Fatalf("progress %+v", p)
	}
}
