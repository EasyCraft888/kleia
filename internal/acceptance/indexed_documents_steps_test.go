package acceptance_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Indexed documents steps (E25-2), on the indexer's world: the documents of
// the indexed folders go through the real router (indexed_documents_seam_
// test.go builds it) to fake modules of document analysis. Kleia ships no
// reader (E38-18): a fake document carries the text its module answers,
// and the name of its file, so a module counts what it read.

// Marks of a fake PDF: one line each, after the PDF signature.
const (
	pdfFile      = "%kleia-file "
	pdfPage      = "%kleia-page "
	pdfEncrypted = "%kleia-encrypted"
	pdfDamaged   = "%kleia-damaged"
	pdfTextMiB   = "%kleia-text-mib "
	// officeFile is the entry of a fake office document naming its file.
	officeFile = "kleia-file"
)

// indexReader is a fake module of document analysis: it reads the fake
// documents of the scenarios and counts, by file, what it was sent.
type indexReader struct {
	id      string
	offsite bool

	mu    sync.Mutex
	reads map[string]int
	total int
	// mediaTypes is the media type each file was last sent with (E25-8).
	mediaTypes map[string]string
}

func (m *indexReader) moduleID() string { return m.id }

func (m *indexReader) remote() bool { return m.offsite }

func (m *indexReader) extract(_ context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	file := fakeDocumentFile(data)
	m.mu.Lock()
	m.total++
	m.reads[file]++
	m.mediaTypes[file] = mediaType
	m.mu.Unlock()
	if text, ok, err := fakeOffice(data); ok {
		return text, err
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return ports.ExtractedText{}, ports.ErrDocumentUnreadable
	}
	var out ports.ExtractedText
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		line := lines.Text()
		switch {
		case line == pdfEncrypted:
			return ports.ExtractedText{}, ports.ErrDocumentEncrypted
		case line == pdfDamaged:
			return ports.ExtractedText{}, ports.ErrDocumentUnreadable
		case strings.HasPrefix(line, pdfPage):
			out.Pages = append(out.Pages, strings.TrimPrefix(line, pdfPage))
		case strings.HasPrefix(line, pdfTextMiB):
			mib, err := strconv.Atoi(strings.TrimPrefix(line, pdfTextMiB))
			if err != nil {
				return ports.ExtractedText{}, errors.Join(ports.ErrDocumentUnreadable, err)
			}
			out.Pages = append(out.Pages, longPages(mib)...)
		}
	}
	return out, nil
}

func (m *indexReader) read(file string) (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reads[file], m.total
}

// mediaType is the media type the module was last sent file with.
func (m *indexReader) mediaType(file string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.mediaTypes[file]
}

// longPages are pages of a text of mib MiB, 64 KiB each.
func longPages(mib int) []string {
	line := "Archived line of the ledger, kept for the record.\n"
	page := strings.Repeat(line, (64<<10)/len(line)+1)
	pages := make([]string, 0, mib*16)
	for range mib * 16 {
		pages = append(pages, page)
	}
	return pages
}

// fakeDocumentFile is the file a fake document names.
func fakeDocumentFile(data []byte) string {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		var name string
		if r, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
			for _, f := range r.File {
				if f.Name == officeFile {
					if rc, err := f.Open(); err == nil {
						var b bytes.Buffer
						_, _ = b.ReadFrom(rc)
						_ = rc.Close()
						name = b.String()
					}
				}
			}
		}
		return name
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		if f, ok := strings.CutPrefix(lines.Text(), pdfFile); ok {
			return f
		}
	}
	return ""
}

// indexedDocuments is what the scenarios set of the document analysis and
// of the indexer's limits on documents.
type indexedDocuments struct {
	settings ports.DocumentAnalysisSettings
	modules  map[string]*indexReader
	order    []string
	// maxDocument and maxText are the limits on a document's bytes and on
	// its extracted text.
	maxDocument, maxText int64
	// books, once a scenario sends e-books to the toolkit, is the fake
	// pandoc-server behind it (E25-9).
	books *fakeBookToolkit
}

func (d *indexedDocuments) module(id string, remote bool) *indexReader {
	m, ok := d.modules[id]
	if !ok {
		m = &indexReader{id: id, reads: map[string]int{}, mediaTypes: map[string]string{}}
		d.modules[id] = m
		d.order = append(d.order, id)
	}
	m.offsite = remote
	return m
}

// wire gives the indexer the router of the scenario and its limits.
func (d *indexedDocuments) wire(deps *knowledge.Deps) error {
	modules := make([]indexReaderModule, 0, len(d.order))
	for _, id := range d.order {
		modules = append(modules, d.modules[id])
	}
	if d.books != nil {
		modules = append(modules, toolkitBookModule(d.books.settings, d.books.client()))
	}
	router, err := indexRouter(d.settings, modules)
	if err != nil {
		return fmt.Errorf("router: %w", err)
	}
	withDocumentExtractor(deps, router)
	withDocumentLimits(deps, d.maxDocument, d.maxText)
	return nil
}

// fakeDocument is a fake document of this file: a PDF of these pages, or
// an office document of this text.
func fakeDocument(file string, pages []string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".pdf":
		var b strings.Builder
		b.WriteString("%PDF-1.7\n" + pdfFile + file + "\n")
		for _, p := range pages {
			b.WriteString(pdfPage + p + "\n")
		}
		b.WriteString("%%EOF\n")
		return []byte(b.String()), nil
	case ".docx":
		return fakeIndexedOffice("wordprocessingml.document.main", file, officeText, strings.Join(pages, "\n\n"))
	case ".xlsx":
		return fakeIndexedOffice("spreadsheetml.sheet.main", file, officeText, strings.Join(pages, "\n\n"))
	case ".pptx":
		return fakeIndexedOffice("presentationml.presentation.main", file, officeText, strings.Join(pages, "\n\n"))
	case ".odt":
		return fakeOpenDocument("text", file, strings.Join(pages, "\n\n"))
	case ".ods":
		return fakeOpenDocument("spreadsheet", file, strings.Join(pages, "\n\n"))
	case ".odp":
		return fakeOpenDocument("presentation", file, strings.Join(pages, "\n\n"))
	}
	return nil, fmt.Errorf("%s: not a document of the scenarios", file)
}

func fakeIndexedOffice(main, file, entry, content string) ([]byte, error) {
	return zipOf(map[string]string{"[Content_Types].xml": ooxmlTypes(main), officeFile: file, entry: content})
}

// fakeOpenDocument is a fake OpenDocument package of this kind (text,
// spreadsheet, presentation) naming its file and holding its text.
func fakeOpenDocument(kind, file, content string) ([]byte, error) {
	return zipOf(map[string]string{
		"mimetype": "application/vnd.oasis.opendocument." + kind, "content.xml": "<o/>",
		officeFile: file, officeText: content,
	})
}

// documentPages reads a table | file | page | text | into the pages of each
// file, in the order of the table (a file with no page has one text).
func documentPages(table *godog.Table) (map[string][]string, []string) {
	pages := map[string][]string{}
	var files []string
	for _, row := range table.Rows[1:] {
		file := row.Cells[0].Value
		if _, ok := pages[file]; !ok {
			files = append(files, file)
		}
		pages[file] = append(pages[file], row.Cells[len(row.Cells)-1].Value)
	}
	return pages, files
}

func indexedDocumentSteps(sc *godog.ScenarioContext, world func() (*indexerWorld, error), pass func(context.Context) error,
	indexed func(context.Context, *indexerWorld) ([]string, error),
) {
	docs := func() (*indexerWorld, *indexedDocuments, error) {
		w, err := world()
		if err != nil {
			return nil, nil, err
		}
		if w.documents == nil {
			w.documents = &indexedDocuments{modules: map[string]*indexReader{}}
		}
		return w, w.documents, nil
	}
	write := func(w *indexerWorld, file string, data []byte) error {
		if err := os.MkdirAll(filepath.Dir(w.path(file)), 0o700); err != nil {
			return fmt.Errorf("folder: %w", err)
		}
		return os.WriteFile(w.path(file), data, 0o600)
	}
	reader := func(id string) (*indexReader, error) {
		_, d, err := docs()
		if err != nil {
			return nil, err
		}
		m, ok := d.modules[id]
		if !ok {
			return nil, fmt.Errorf("no module %q in the scenario", id)
		}
		return m, nil
	}

	step(sc, `^indexed documents are limited to (\d+) MiB, and their extracted text to (\d+) MiB$`, func(document, text int64) error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		d.maxDocument, d.maxText = document<<20, text<<20
		return nil
	})
	step(sc, `^the document analysis sends PDF and Office documents to the module "([^"]+)", on this computer$`, func(id string) error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		d.module(id, false)
		d.settings.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {id}, ports.DocumentOffice: {id}}
		return nil
	})
	step(sc, `^the document analysis sends PDF documents to the module "([^"]+)", on another computer, then to "([^"]+)"$`, func(remote, next string) error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		d.module(remote, true)
		d.settings.Routes[ports.DocumentPDF] = []string{remote, next}
		return nil
	})
	step(sc, `^the document analysis sends PDF documents only to the module "([^"]+)", on another computer$`, func(remote string) error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		d.module(remote, true)
		d.settings.Routes[ports.DocumentPDF] = []string{remote}
		return nil
	})
	step(sc, `^the user never consented to the module "([^"]+)"$`, func(id string) error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		delete(d.settings.ConsentedAt, id)
		return nil
	})
	step(sc, `^the folder "([^"]+)" holds the documents:$`, func(folder string, table *godog.Table) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		pages, files := documentPages(table)
		for _, f := range files {
			file := folder + "/" + f
			data, err := fakeDocument(file, pages[f])
			if err != nil {
				return err
			}
			if err := write(w, file, data); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the document "([^"]+)" now holds the pages:$`, func(file string, table *godog.Table) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		var pages []string
		for _, row := range table.Rows[1:] {
			pages = append(pages, row.Cells[1].Value)
		}
		data, err := fakeDocument(file, pages)
		if err != nil {
			return err
		}
		return write(w, file, data)
	})
	step(sc, `^"([^"]+)" is a PDF protected by a password$`, func(file string) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		return write(w, file, []byte("%PDF-1.7\n"+pdfFile+file+"\n"+pdfEncrypted+"\n%%EOF\n"))
	})
	step(sc, `^"([^"]+)" is a damaged Word document$`, func(file string) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		data, err := fakeIndexedOffice("wordprocessingml.document.main", file, officeDamaged, "")
		if err != nil {
			return err
		}
		return write(w, file, data)
	})
	step(sc, `^"([^"]+)" is a PDF of (\d+) MiB$`, func(file string, mib int64) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		if err := write(w, file, []byte("%PDF-1.7\n"+pdfFile+file+"\n"+pdfPage+"A scanned page.\n")); err != nil {
			return err
		}
		// A sparse file: its size, not its bytes, is over the limit.
		return os.Truncate(w.path(file), mib<<20)
	})
	step(sc, `^"([^"]+)" is a document of (\d+) MiB$`, func(file string, mib int64) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		data, err := fakeDocument(file, []string{"A large document."})
		if err != nil {
			return err
		}
		if err := write(w, file, data); err != nil {
			return err
		}
		// A sparse file: its size, not its bytes, is over the limit.
		return os.Truncate(w.path(file), mib<<20)
	})
	step(sc, `^"([^"]+)" is a PDF whose text is (\d+) MiB$`, func(file string, mib int) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		return write(w, file, fmt.Appendf(nil, "%%PDF-1.7\n%s%s\n%s%d\n%%%%EOF\n", pdfFile, file, pdfTextMiB, mib))
	})
	step(sc, `^the indexer made a pass that indexed "([^"]+)"$`, func(ctx context.Context, file string) error {
		if err := pass(ctx); err != nil {
			return err
		}
		w, _, err := docs()
		if err != nil {
			return err
		}
		got, err := indexed(ctx, w)
		if err != nil {
			return err
		}
		if !slices.Contains(got, file) {
			return fmt.Errorf("%s is not indexed after the pass: %v (progress %+v)", file, got, w.ix.Progress())
		}
		return nil
	})

	step(sc, `^knowledge\.search for "([^"]+)" finds "([^"]+)" in "([^"]+)", page (\d+)$`, func(ctx context.Context, q, text, file string, page int) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		search := knowledge.NewSearch(knowledge.SearchDeps{
			Index:    w.index,
			Embedder: func() (ports.Embedder, error) { return w.embedder, nil },
			Scope: func(context.Context) (ports.KnowledgeScope, error) {
				w.mu.Lock()
				defer w.mu.Unlock()
				return scope.Default(w.sources), nil
			},
		})
		args, err := json.Marshal(map[string]any{"query": q})
		if err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
		out, err := search.Run(ctx, args)
		if err != nil {
			return fmt.Errorf("knowledge.search: %w", err)
		}
		var data struct {
			Results []map[string]any `json:"results"`
		}
		if err := json.Unmarshal(out.Data, &data); err != nil {
			return fmt.Errorf("result data: %w", err)
		}
		i := slices.IndexFunc(data.Results, func(r map[string]any) bool { return r["text"] == text })
		if i < 0 {
			return fmt.Errorf("no passage %q (a passage never spans two pages) in %v", text, data.Results)
		}
		r := data.Results[i]
		if r["source"] != w.path(file) || r["page"] != float64(page) {
			return fmt.Errorf("passage %v, want the source %s and the page %d", r, w.path(file), page)
		}
		if want := fmt.Sprintf("page %d", page); !strings.Contains(out.Text, want) {
			return fmt.Errorf("the model reads %q, without %q", out.Text, want)
		}
		return nil
	})

	step(sc, `^the indexer lists no file as not indexed$`, func() error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		p := w.ix.Progress()
		if got, n := notIndexed(p), notIndexedCount(p); len(got) != 0 || n != 0 {
			return fmt.Errorf("not indexed (%d): %+v", n, got)
		}
		return nil
	})
	// The code of an encrypted or unreadable document is not fixed by
	// E25-2: it names its reason.
	step(sc, `^the indexer lists as not indexed:$`, func(table *godog.Table) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		p := w.ix.Progress()
		got, n := notIndexed(p), notIndexedCount(p)
		rows := table.Rows[1:]
		if len(got) != len(rows) || n != len(rows) {
			return fmt.Errorf("not indexed (%d): %+v, want %d files", n, got, len(rows))
		}
		for _, row := range rows {
			ref, reason := w.path(row.Cells[0].Value), row.Cells[1].Value
			if !slices.ContainsFunc(got, func(f notIndexedFile) bool { return f.Ref == ref && strings.Contains(f.Code, reason) }) {
				return fmt.Errorf("%s is not listed with a code naming %q: %+v", ref, reason, got)
			}
		}
		return nil
	})
	step(sc, `^the indexer lists "([^"]+)" as not indexed with the code "([^"]+)"(?: and the type "([^"]+)")?$`, func(file, code, docType string) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		p := w.ix.Progress()
		got, n := notIndexed(p), notIndexedCount(p)
		if len(got) != 1 || n != 1 {
			return fmt.Errorf("not indexed (%d): %+v, want %s alone", n, got, file)
		}
		f := got[0]
		if f.Ref != w.path(file) || f.Code != code || (docType != "" && f.Params["type"] != docType) {
			return fmt.Errorf("not indexed: %+v, want %s with %s %s", f, w.path(file), code, docType)
		}
		return nil
	})

	step(sc, `^the module "([^"]+)" received no document$`, func(id string) error {
		m, err := reader(id)
		if err != nil {
			return err
		}
		if _, total := m.read(""); total != 0 {
			return fmt.Errorf("the module %s received %d documents", id, total)
		}
		return nil
	})
	step(sc, `^the module "([^"]+)" never read "([^"]+)"$`, func(id, file string) error {
		m, err := reader(id)
		if err != nil {
			return err
		}
		if n, _ := m.read(file); n != 0 {
			return fmt.Errorf("the module %s read %s %d times", id, file, n)
		}
		return nil
	})
	step(sc, `^the module "([^"]+)" read "([^"]+)" as "([^"]+)"$`, func(id, file, mediaType string) error {
		m, err := reader(id)
		if err != nil {
			return err
		}
		if got := m.mediaType(file); got != mediaType {
			return fmt.Errorf("the module %s was sent %s as %q, want %q", id, file, got, mediaType)
		}
		return nil
	})
	indexedBookSteps(sc, docs, write)
	step(sc, `^the module "([^"]+)" read "([^"]+)" (once|twice)$`, func(id, file, times string) error {
		m, err := reader(id)
		if err != nil {
			return err
		}
		want := map[string]int{"once": 1, "twice": 2}[times]
		if n, _ := m.read(file); n != want {
			return fmt.Errorf("the module %s read %s %d times, want %d", id, file, n, want)
		}
		return nil
	})
}
