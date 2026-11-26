package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// EPUB steps (E25-9), on the indexer's world: an e-book of the indexed
// folders goes through the real router to the real toolkit module, whose
// requests reach a fake pandoc-server (httptest) behind the toolkit's
// convert route. A scenario's book is a real EPUB zip: its chapters are
// XHTML files, and an entry names its file so the fake counts what it was
// sent.

// bookConvertPath is the toolkit's route to pandoc-server (ADR 0067).
const bookConvertPath = "/v1/convert/epub"

// fakeBookToolkit is the toolkit as the scenarios see it: its settings and
// a fake pandoc-server every request to the toolkit's address reaches.
type fakeBookToolkit struct {
	settings ports.ToolkitSettings
	server   *httptest.Server

	mu       sync.Mutex
	received int            // requests of any kind
	converts map[string]int // conversions, by file
	from     map[string]string
}

func newFakeBookToolkit() *fakeBookToolkit {
	f := &fakeBookToolkit{converts: map[string]int{}, from: map[string]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	f.settings = ports.ToolkitSettings{URL: f.server.URL}
	return f
}

// client sends every request, whatever the toolkit's address, to the fake.
func (f *fakeBookToolkit) client() *http.Client {
	target, _ := url.Parse(f.server.URL)
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, ""
		return http.DefaultTransport.RoundTrip(r)
	})}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// pandocRequest is the part of pandoc-server's request the fake reads.
type pandocRequest struct {
	Text string `json:"text"`
	From string `json:"from"`
	To   string `json:"to"`
}

// serve is pandoc-server behind the toolkit's proxy: POST
// /v1/convert/epub, the EPUB in base64, answered with the pandoc AST in
// the JSON envelope of pandoc-server.
func (f *fakeBookToolkit) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.received++
	f.mu.Unlock()
	if r.Method != http.MethodPost || r.URL.Path != bookConvertPath {
		http.NotFound(w, r)
		return
	}
	var req pandocRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	data, err := base64.StdEncoding.DecodeString(req.Text)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "not base64"})
		return
	}
	file := fakeDocumentFile(data)
	f.mu.Lock()
	f.converts[file]++
	f.from[file] = req.From
	f.mu.Unlock()
	if req.From != "epub" || req.To != "json" {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "unexpected formats " + req.From + " to " + req.To})
		return
	}
	ast, err := fakeBookAST(data)
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"output": string(ast), "base64": false, "messages": []any{}})
}

func (f *fakeBookToolkit) counts(file string) (converts, received int, from string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.converts[file], f.received, f.from[file]
}

var (
	bookHeading   = regexp.MustCompile(`<h1>(.*?)</h1>`)
	bookParagraph = regexp.MustCompile(`<p>(.*?)</p>`)
)

// fakeBookAST is the pandoc AST of a book of the scenarios: each chapter
// file, in order, as a level-1 header and its paragraphs.
func fakeBookAST(data []byte) ([]byte, error) {
	entries, err := unzipEntries(data)
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range entries {
		if strings.HasPrefix(name, "OEBPS/chapter-") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	blocks := []any{}
	for _, name := range names {
		x := entries[name]
		if m := bookHeading.FindStringSubmatch(x); m != nil {
			blocks = append(blocks, map[string]any{"t": "Header", "c": []any{1, []any{"", []any{}, []any{}}, pandocInlines(m[1])}})
		}
		for _, p := range bookParagraph.FindAllStringSubmatch(x, -1) {
			blocks = append(blocks, map[string]any{"t": "Para", "c": pandocInlines(p[1])})
		}
	}
	return json.Marshal(map[string]any{"pandoc-api-version": []int{1, 23, 1}, "meta": map[string]any{}, "blocks": blocks})
}

// pandocInlines are the inlines of a text: words and spaces.
func pandocInlines(text string) []any {
	out := []any{}
	for i, word := range strings.Fields(text) {
		if i > 0 {
			out = append(out, map[string]any{"t": "Space"})
		}
		out = append(out, map[string]any{"t": "Str", "c": word})
	}
	return out
}

// fakeBook is an EPUB of these chapters (title, text), naming its file;
// drm adds the rights and encryption manifests of a protected book.
func fakeBook(file string, chapters [][2]string, drm bool) ([]byte, error) {
	entries := map[string]string{
		"mimetype":               "application/epub+zip",
		"META-INF/container.xml": `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/content.opf":      `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata/><manifest/><spine/></package>`,
		officeFile:               file,
	}
	for i, c := range chapters {
		entries[fmt.Sprintf("OEBPS/chapter-%02d.xhtml", i+1)] = fmt.Sprintf(
			`<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>%s</h1><p>%s</p></body></html>`, c[0], c[1])
	}
	if drm {
		entries["META-INF/rights.xml"] = `<?xml version="1.0"?><rights xmlns="http://ns.adobe.com/adept"/>`
		entries["META-INF/encryption.xml"] = `<?xml version="1.0"?><encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/><enc:CipherData><enc:CipherReference URI="OEBPS/chapter-01.xhtml"/></enc:CipherData></enc:EncryptedData></encryption>`
	}
	return zipOf(entries)
}

func indexedBookSteps(sc *godog.ScenarioContext, docs func() (*indexerWorld, *indexedDocuments, error),
	write func(*indexerWorld, string, []byte) error,
) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if ixw != nil && ixw.documents != nil && ixw.documents.books != nil {
			ixw.documents.books.server.Close()
		}
		return ctx, nil
	})
	books := func() (*indexerWorld, *fakeBookToolkit, error) {
		w, d, err := docs()
		if err != nil {
			return nil, nil, err
		}
		if d.books == nil {
			return nil, nil, fmt.Errorf("no toolkit in the scenario")
		}
		return w, d.books, nil
	}

	step(sc, `^the document analysis sends e-books to the Kleia toolkit, on this computer$`, func() error {
		_, d, err := docs()
		if err != nil {
			return err
		}
		if d.books == nil {
			d.books = newFakeBookToolkit()
		}
		d.settings.Routes = map[ports.DocumentType][]string{ebookType: {ports.KleiaToolkit}}
		return nil
	})
	step(sc, `^the Kleia toolkit runs on another computer$`, func() error {
		_, t, err := books()
		if err != nil {
			return err
		}
		t.settings = ports.ToolkitSettings{URL: "https://toolkit.example.org"}
		return nil
	})
	step(sc, `^the book "([^"]+)" holds the chapters:$`, func(file string, table *godog.Table) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		var chapters [][2]string
		for _, row := range table.Rows[1:] {
			chapters = append(chapters, [2]string{row.Cells[0].Value, row.Cells[1].Value})
		}
		data, err := fakeBook(file, chapters, false)
		if err != nil {
			return err
		}
		return write(w, file, data)
	})
	step(sc, `^the book "([^"]+)" is protected by DRM$`, func(file string) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		data, err := fakeBook(file, [][2]string{{"Sealed", "A chapter nobody may read."}}, true)
		if err != nil {
			return err
		}
		return write(w, file, data)
	})
	step(sc, `^the book "([^"]+)" weighs (\d+) MiB$`, func(file string, mib int64) error {
		w, _, err := docs()
		if err != nil {
			return err
		}
		data, err := fakeBook(file, [][2]string{{"Maps", "Every map of the world."}}, false)
		if err != nil {
			return err
		}
		if err := write(w, file, data); err != nil {
			return err
		}
		// A sparse file: its size, not its bytes, is over the limit.
		return os.Truncate(w.path(file), mib<<20)
	})

	step(sc, `^knowledge\.search for "([^"]+)" finds "([^"]+)" in "([^"]+)", chapter "([^"]+)"$`, func(ctx context.Context, q, text, file, chapter string) error {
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
			return fmt.Errorf("no passage %q (a passage never spans two chapters) in %v (progress %+v)", text, data.Results, w.ix.Progress())
		}
		r := data.Results[i]
		if r["source"] != w.path(file) || r["chapter"] != chapter {
			return fmt.Errorf("passage %v, want the source %s and the chapter %q", r, w.path(file), chapter)
		}
		if want := "chapter «" + chapter + "»"; !strings.Contains(out.Text, want) {
			return fmt.Errorf("the model reads %q, without %q", out.Text, want)
		}
		return nil
	})
	step(sc, `^the toolkit converted "([^"]+)" once, from EPUB$`, func(file string) error {
		_, t, err := books()
		if err != nil {
			return err
		}
		if n, _, from := t.counts(file); n != 1 || from != "epub" {
			return fmt.Errorf("the toolkit converted %s %d times, from %q; want once, from epub", file, n, from)
		}
		return nil
	})
	step(sc, `^the toolkit never received "([^"]+)"$`, func(file string) error {
		_, t, err := books()
		if err != nil {
			return err
		}
		if n, _, _ := t.counts(file); n != 0 {
			return fmt.Errorf("the toolkit received %s %d times", file, n)
		}
		return nil
	})
	step(sc, `^the toolkit received no document$`, func() error {
		_, t, err := books()
		if err != nil {
			return err
		}
		if _, n, _ := t.counts(""); n != 0 {
			return fmt.Errorf("the toolkit received %d requests", n)
		}
		return nil
	})
}

// unzipEntries are the entries of a zip, by name.
func unzipEntries(data []byte) (map[string]string, error) {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a zip: %w", err)
	}
	out := make(map[string]string, len(r.File))
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		out[f.Name] = string(b)
	}
	return out, nil
}
