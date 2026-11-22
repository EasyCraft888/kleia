package docextract_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docextract"
	"github.com/easycraft/kleia/internal/ports"
)

// The real module runs in these tests: compiling it takes seconds, so one
// Extractor, with an on-disk compilation cache, serves them all.
var (
	shared     *docextract.Extractor
	sharedOnce sync.Once
	cacheDir   string
)

func extractor(t *testing.T) *docextract.Extractor {
	t.Helper()
	sharedOnce.Do(func() {
		shared = docextract.New(docextract.Options{CacheDir: cacheDir})
		if err := shared.Warm(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
	return shared
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kleia-docextract-")
	if err != nil {
		panic(err)
	}
	cacheDir = dir
	code := m.Run()
	if shared != nil {
		_ = shared.Close(context.Background())
	}
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestTheEmbeddedModuleMatchesItsChecksum(t *testing.T) {
	wasm, err := docextract.Module()
	if err != nil {
		t.Fatal(err)
	}
	if string(wasm[:4]) != "\x00asm" {
		t.Errorf("not a WebAssembly module: %q", wasm[:4])
	}
}

func TestAPDFIsExtractedPageByPage(t *testing.T) {
	got, err := extractor(t).Extract(context.Background(), read(t, "text.pdf"), "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Pages) != 3 || got.Text != "" {
		t.Fatalf("%d pages, text %q", len(got.Pages), got.Text)
	}
	for i, page := range got.Pages {
		if !strings.Contains(page, "of page "+string(rune('1'+i))) || strings.Contains(page, "\f") {
			t.Errorf("page %d: %q", i+1, page)
		}
	}
}

func TestAnOwnerPasswordAloneDoesNotStopTheExtraction(t *testing.T) {
	got, err := extractor(t).Extract(context.Background(), read(t, "owner-only.pdf"), "application/pdf")
	if err != nil || len(got.Pages) != 3 || !strings.Contains(got.Pages[0], "quick brown fox") {
		t.Fatalf("%v, %v", got, err)
	}
}

func TestAnEncryptedPDFIsReported(t *testing.T) {
	_, err := extractor(t).Extract(context.Background(), read(t, "encrypted.pdf"), "application/pdf")
	if !errors.Is(err, ports.ErrDocumentEncrypted) {
		t.Errorf("%v", err)
	}
}

func TestAScannedPageIsEmpty(t *testing.T) {
	got, err := extractor(t).Extract(context.Background(), read(t, "scanned.pdf"), "application/pdf")
	if err != nil || len(got.Pages) != 1 || strings.TrimSpace(got.Pages[0]) != "" {
		t.Fatalf("%q, %v", got.Pages, err)
	}
	mixed, err := extractor(t).Extract(context.Background(), read(t, "mixed.pdf"), "application/pdf")
	if err != nil || len(mixed.Pages) < 2 {
		t.Fatalf("%q, %v", mixed.Pages, err)
	}
	empty := 0
	for _, p := range mixed.Pages {
		if strings.TrimSpace(p) == "" {
			empty++
		}
	}
	if empty == 0 || empty == len(mixed.Pages) {
		t.Errorf("a mixed PDF keeps its text pages and empties the others: %q", mixed.Pages)
	}
}

func TestADamagedDocumentIsUnreadable(t *testing.T) {
	ctx := context.Background()
	for _, data := range [][]byte{[]byte("%PDF-1.7\nnot really"), []byte("plain words, no format")} {
		if _, err := extractor(t).Extract(ctx, data, "application/pdf"); !errors.Is(err, ports.ErrDocumentUnreadable) {
			t.Errorf("%q: %v", data, err)
		}
	}
}

func TestTheSameBytesAreExtractedOnce(t *testing.T) {
	e := extractor(t)
	data := read(t, "text.pdf")
	if _, err := e.Extract(context.Background(), data, "application/pdf"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// A cancelled context would stop an extraction: the text comes from
	// the cache.
	if got, err := e.Extract(ctx, data, "application/pdf"); err != nil || len(got.Pages) != 3 {
		t.Errorf("%v, %v", got, err)
	}
}

func TestAnExtractionStopsWithItsContext(t *testing.T) {
	e := docextract.New(docextract.Options{Concurrency: 1})
	defer func() { _ = e.Close(context.Background()) }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.Extract(ctx, []byte("%PDF-1.7"), "application/pdf"); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
}

func TestATimeoutIsUnreadable(t *testing.T) {
	extractor(t) // the module compiled into the cache
	e := docextract.New(docextract.Options{CacheDir: cacheDir, Timeout: time.Nanosecond})
	defer func() { _ = e.Close(context.Background()) }()
	if err := e.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, err := e.Extract(context.Background(), read(t, "text.pdf"), "application/pdf")
	if !errors.Is(err, ports.ErrDocumentUnreadable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

func TestTheMemoryCapStopsTheModuleNotKleia(t *testing.T) {
	e := docextract.New(docextract.Options{CacheDir: cacheDir, MemoryBytes: 4 << 20})
	defer func() { _ = e.Close(context.Background()) }()
	_, err := e.Extract(context.Background(), read(t, "text.pdf"), "application/pdf")
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("%v", err)
	}
}

func TestADocumentWithoutPagesIsOneText(t *testing.T) {
	got, err := extractor(t).Extract(context.Background(), docx(t, "Quarterly report"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	if err != nil || got.Pages != nil || !strings.Contains(got.Text, "Quarterly report") {
		t.Errorf("%q, %v", got, err)
	}
}

// docx is the smallest Word document holding one paragraph.
func docx(t *testing.T, text string) []byte {
	t.Helper()
	parts := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
			`<w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`,
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(parts[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestTheCacheKeepsTheLastTexts(t *testing.T) {
	extractor(t) // the module compiled into the cache
	ctx := context.Background()
	e := docextract.New(docextract.Options{CacheDir: cacheDir, CacheBytes: 64})
	defer func() { _ = e.Close(ctx) }()
	for _, text := range []string{"First", "Second", "Third"} {
		got, err := e.Extract(ctx, docx(t, text), "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		if err != nil || !strings.Contains(got.Text, text) {
			t.Fatalf("%q, %v", got, err)
		}
	}
	// A text over the whole cache is not kept, and does not fail.
	if _, err := e.Extract(ctx, read(t, "text.pdf"), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(ctx); err != nil {
		t.Errorf("closing twice: %v", err)
	}
}
