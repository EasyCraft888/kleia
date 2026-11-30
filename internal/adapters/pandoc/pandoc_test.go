package pandoc_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/pandoc"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The acceptance scenarios (features/knowledge/epub.feature) cover the
// flow through the indexer; these are the edges of the converter, over
// the hand-written answers of testdata/handwritten.

// request is what pandoc-server received.
type request struct {
	method, path, accept, contentType string
	from, to                          string
	book                              []byte
}

type server struct {
	httpServer *httptest.Server
	mu         sync.Mutex
	got        []request
}

func newServer(t *testing.T, handle http.HandlerFunc) *server {
	t.Helper()
	server := &server{}
	server.httpServer = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, incoming *http.Request) {
		request := request{method: incoming.Method, path: incoming.URL.Path, accept: incoming.Header.Get("Accept"), contentType: incoming.Header.Get("Content-Type")}
		var body struct{ Text, From, To string }
		if json.NewDecoder(incoming.Body).Decode(&body) == nil {
			request.from, request.to = body.From, body.To
			request.book, _ = base64.StdEncoding.DecodeString(body.Text)
		}
		server.mu.Lock()
		server.got = append(server.got, request)
		server.mu.Unlock()
		handle(writer, incoming)
	}))
	t.Cleanup(server.httpServer.Close)
	return server
}

func (server *server) requests() []request {
	server.mu.Lock()
	defer server.mu.Unlock()
	return append([]request(nil), server.got...)
}

func answering(status int, body string) http.HandlerFunc {
	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, body)
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "handwritten", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// book is an EPUB zip of these extra entries.
func book(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	entries := map[string]string{"mimetype": "application/epub+zip", "OEBPS/ch01.xhtml": "<h1>One</h1>"}
	for key, value := range extra {
		entries[key] = value
	}
	for name, content := range entries {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(entry, content)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// extract converts data with a converter of options.
func extract(t *testing.T, options pandoc.Options, ctx context.Context, data []byte) (ports.ExtractedText, error) {
	t.Helper()
	converter, err := pandoc.New(options)
	if err != nil {
		return ports.ExtractedText{}, err
	}
	return converter.Extract(ctx, data, ports.EPUBMediaType)
}

func encryption(algorithm, uri string) string {
	return `<?xml version="1.0"?><encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">` +
		`<enc:EncryptedData><enc:EncryptionMethod Algorithm="` + algorithm + `"/><enc:CipherData><enc:CipherReference URI="` + uri + `"/></enc:CipherData></enc:EncryptedData></encryption>`
}

func TestBookConvertedIntoChapters(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, fixture(t, "success_two_chapters.json")))
	data := book(t, nil)
	got, err := extract(t, pandoc.Options{ID: "kleia_toolkit", URL: server.httpServer.URL + "/"}, context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	requests := server.requests()
	if len(requests) != 1 {
		t.Fatalf("requests %+v", requests)
	}
	request := requests[0]
	if request.method != http.MethodPost || request.path != "/" || request.accept != "application/json" ||
		request.contentType != "application/json" || request.from != "epub" || request.to != "json" || !bytes.Equal(request.book, data) {
		t.Fatalf("request %+v", request)
	}
	if len(got.Chapters) != 3 || got.Text != "" || len(got.Pages) != 0 {
		t.Fatalf("chapters %+v", got)
	}
	front, departure, arrival := got.Chapters[0], got.Chapters[1], got.Chapters[2]
	if front.Title != "" || front.Text != "The Voyage, a novel." {
		t.Errorf("text before the first chapter %+v", front)
	}
	if departure.Title != "Departure" {
		t.Errorf("title %q, want it without its footnote", departure.Title)
	}
	for _, want := range []string{"The ship left Nantes at dawn.", "On deck", "ropes", "sails"} {
		if !strings.Contains(departure.Text, want) {
			t.Errorf("chapter %q lacks %q", departure.Text, want)
		}
	}
	for _, unwanted := range []string{"map", "ornament", "ch01", "deck\"", "images/"} {
		if strings.Contains(departure.Text, unwanted) {
			t.Errorf("chapter %q holds %q", departure.Text, unwanted)
		}
	}
	if arrival.Title != "Arrival in Lyon" || !strings.Contains(arrival.Text, "The travellers reached the Lyon office by night.") ||
		!strings.Contains(arrival.Text, "log: arrived 23:40") || strings.Contains(arrival.Text, "example.org") {
		t.Errorf("chapter %+v", arrival)
	}
}

func TestAnswers(t *testing.T) {
	for name, testCase := range map[string]struct {
		status int
		body   string
		want   error
		code   errcode.Code
	}{
		"images only":         {http.StatusOK, fixture(t, "success_images_only.json"), ports.ErrDocumentNoText, ""},
		"conversion error":    {http.StatusOK, fixture(t, "conversion_error.json"), ports.ErrDocumentUnreadable, ""},
		"binary output":       {http.StatusOK, fixture(t, "binary_output.json"), nil, errcode.SettingsProviderUnreachable},
		"output not an AST":   {http.StatusOK, `{"output":"<html/>","base64":false}`, nil, errcode.SettingsProviderUnreachable},
		"not JSON":            {http.StatusOK, `<html>proxy</html>`, nil, errcode.SettingsProviderUnreachable},
		"400":                 {http.StatusBadRequest, `bad`, ports.ErrDocumentUnreadable, ""},
		"401":                 {http.StatusUnauthorized, ``, nil, errcode.SettingsProviderUnauthorized},
		"404 (older toolkit)": {http.StatusNotFound, ``, nil, errcode.SettingsProviderUnsupported},
		"413":                 {http.StatusRequestEntityTooLarge, ``, nil, errcode.DocumentAnalysisTooLarge},
		"500":                 {http.StatusInternalServerError, `timeout`, nil, errcode.SettingsProviderUnreachable},
	} {
		t.Run(name, func(t *testing.T) {
			server := newServer(t, answering(testCase.status, testCase.body))
			_, err := extract(t, pandoc.Options{ID: "kleia_toolkit", URL: server.httpServer.URL}, context.Background(), book(t, nil))
			if testCase.want != nil && !errors.Is(err, testCase.want) {
				t.Fatalf("err %v, want %v", err, testCase.want)
			}
			if testCase.code != "" {
				coded, ok := errcode.As(err)
				if !ok || coded.Code != testCase.code {
					t.Fatalf("err %v, want the code %s", err, testCase.code)
				}
			}
		})
	}
}

// DRM is found in the zip directory, before anything is sent; font
// obfuscation is not DRM.
func TestProtectedBooksAreNeverSent(t *testing.T) {
	for name, testCase := range map[string]struct {
		extra map[string]string
		data  []byte
		want  error
	}{
		"rights manifest":   {extra: map[string]string{"META-INF/rights.xml": "<rights/>"}, want: ports.ErrDocumentEncrypted},
		"content encrypted": {extra: map[string]string{"META-INF/encryption.xml": encryption("http://www.w3.org/2001/04/xmlenc#aes128-cbc", "OEBPS/ch01.xhtml")}, want: ports.ErrDocumentEncrypted},
		"manifest broken":   {extra: map[string]string{"META-INF/encryption.xml": "<encryption"}, want: ports.ErrDocumentUnreadable},
		"not a zip":         {data: []byte("not an epub"), want: ports.ErrDocumentUnreadable},
		"fonts obfuscated":  {extra: map[string]string{"META-INF/encryption.xml": encryption("http://www.idpf.org/2008/embedding", "OEBPS/fonts/a.otf")}},
		"Adobe font":        {extra: map[string]string{"META-INF/encryption.xml": encryption("http://ns.adobe.com/pdf/enc#RC", "OEBPS/fonts/b")}},
		"font encrypted":    {extra: map[string]string{"META-INF/encryption.xml": encryption("http://www.w3.org/2001/04/xmlenc#aes128-cbc", "OEBPS/Fonts/C.WOFF2")}},
	} {
		t.Run(name, func(t *testing.T) {
			server := newServer(t, answering(http.StatusOK, fixture(t, "success_two_chapters.json")))
			data := testCase.data
			if data == nil {
				data = book(t, testCase.extra)
			}
			_, err := extract(t, pandoc.Options{URL: server.httpServer.URL}, context.Background(), data)
			sent := len(server.requests())
			if testCase.want == nil {
				if err != nil || sent != 1 {
					t.Fatalf("err %v, %d requests: a book with obfuscated fonts is converted", err, sent)
				}
				return
			}
			if !errors.Is(err, testCase.want) || sent != 0 {
				t.Fatalf("err %v, %d requests; want %v and nothing sent", err, sent, testCase.want)
			}
		})
	}
}

func TestTooLargeBeforeTheUpload(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, fixture(t, "success_two_chapters.json")))
	data := book(t, nil)
	_, err := extract(t, pandoc.Options{MaxBytes: int64(len(data)) - 1, URL: server.httpServer.URL}, context.Background(), data)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.DocumentAnalysisTooLarge || coded.Params["limit"] != "1" || len(server.requests()) != 0 {
		t.Fatalf("err %v, %d requests", err, len(server.requests()))
	}
}

func TestInvalidAddresses(t *testing.T) {
	for _, address := range []string{"", "ftp://host", "http://", "http://host?q=1", "::"} {
		_, err := extract(t, pandoc.Options{URL: address}, context.Background(), book(t, nil))
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidURL {
			t.Errorf("%q: err %v", address, err)
		}
	}
}

func TestRedirectRefused(t *testing.T) {
	server := newServer(t, func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, "http://elsewhere.example/", http.StatusFound)
	})
	_, err := extract(t, pandoc.Options{URL: server.httpServer.URL}, context.Background(), book(t, nil))
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnreachable || len(server.requests()) != 1 {
		t.Fatalf("err %v, %d requests", err, len(server.requests()))
	}
}

func TestCancelIsTheContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	server := newServer(t, func(writer http.ResponseWriter, _ *http.Request) {
		cancel()
		writer.WriteHeader(http.StatusOK)
	})
	_, err := extract(t, pandoc.Options{URL: server.httpServer.URL}, ctx, book(t, nil))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
}

func TestChaptersOfAnASTWithNoHeader(t *testing.T) {
	got, err := pandoc.Chapters([]byte(`{"blocks":[{"t":"Para","c":[{"t":"Str","c":"Only"},{"t":"Space"},{"t":"Str","c":"text."}]},{"t":"LineBlock","c":[[{"t":"Str","c":"a"}],[{"t":"Str","c":"b"}]]},{"t":"Header","c":[1,["",[],[]],[]]}]}`))
	if err != nil || len(got) != 1 || got[0].Title != "" || got[0].Text != "Only text.\n\na\nb" {
		t.Fatalf("chapters %+v, %v", got, err)
	}
	if _, err := pandoc.Chapters([]byte(`[]`)); err == nil {
		t.Fatal("an array is not a pandoc AST")
	}
}

// TestRecordedAnswerOfARealServer replays the answer of a real
// pandoc-server 3.11 behind the toolkit's proxy (testdata/recorded).
func TestRecordedAnswerOfARealServer(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "recorded", "two_chapters.json"))
	if err != nil {
		t.Fatal(err)
	}
	server := newServer(t, answering(http.StatusOK, string(data)))
	got, err := extract(t, pandoc.Options{ID: "kleia_toolkit", URL: server.httpServer.URL}, context.Background(), book(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := []ports.ExtractedChapter{
		{Title: "Arrival in Lyon", Text: "The train reached Lyon at dawn."},
		{Title: "The market", Text: "Cheese and bread."},
	}
	if !reflect.DeepEqual(got.Chapters, want) {
		t.Fatalf("chapters %+v, want %+v", got.Chapters, want)
	}
}

// An answer over the bound, or a conversion over its timeout, is the
// book's: too large, skipped like any other, never the toolkit's failure.
func TestBookTooBigToConvertIsTooLarge(t *testing.T) {
	cases := map[string]struct {
		handle  http.HandlerFunc
		timeout time.Duration
	}{
		"answer over the bound": {handle: func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			chunk := bytes.Repeat([]byte(" "), 1<<20)
			for range 65 {
				if _, err := writer.Write(chunk); err != nil {
					return
				}
			}
		}},
		"conversion over its timeout": {timeout: 50 * time.Millisecond, handle: func(_ http.ResponseWriter, request *http.Request) {
			<-request.Context().Done()
		}},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			server := newServer(t, testCase.handle)
			_, err := extract(t, pandoc.Options{ID: "kleia_toolkit", Timeout: testCase.timeout, URL: server.httpServer.URL}, context.Background(), book(t, nil))
			if coded, ok := errcode.As(err); !ok || coded.Code != errcode.DocumentAnalysisTooLarge {
				t.Fatalf("err %v, want %s", err, errcode.DocumentAnalysisTooLarge)
			}
		})
	}
}

// A cancelled caller is not the book's fault.
func TestCancelledCallerIsNotTooLarge(t *testing.T) {
	server := newServer(t, func(_ http.ResponseWriter, request *http.Request) { <-request.Context().Done() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := extract(t, pandoc.Options{ID: "kleia_toolkit", URL: server.httpServer.URL}, ctx, book(t, nil))
	if coded, ok := errcode.As(err); ok && coded.Code == errcode.DocumentAnalysisTooLarge {
		t.Fatalf("err %v: a cancelled caller is not a book too large", err)
	}
}
