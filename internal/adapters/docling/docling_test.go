package docling_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The acceptance scenarios (features/documents/docling.feature) cover the
// flows; these are the edges they do not reach.

const (
	secret   = "dk-secret-unit"
	content  = "%PDF-1.7 confidential body"
	markdown = "# Confidential Markdown"
	success  = `{"document": {"md_content": "# Confidential Markdown"}, "status": "success"}`
)

type keychain map[ports.SecretRef]string

func (k keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := k[ref]; ok {
		return v, nil
	}
	return "", ports.ErrSecretNotFound
}

// request is what docling-serve received.
type request struct {
	path, apiKey, hasKey, fileName    string
	toFormats, doOCR, imageExportMode string
}

// server is a docling-serve answering every request with handle.
type server struct {
	srv    *httptest.Server
	mu     sync.Mutex
	got    []request
	handle func(w http.ResponseWriter, r *http.Request)
}

func newServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) *server {
	t.Helper()
	s := &server{handle: handle}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := request{path: r.URL.Path, apiKey: r.Header.Get("X-Api-Key")}
		if _, ok := r.Header["X-Api-Key"]; ok {
			req.hasKey = "yes"
		}
		if r.URL.Path == "/v1/convert/file" {
			if _, h, err := r.FormFile("files"); err == nil {
				req.fileName = h.Filename
			}
			req.toFormats, req.doOCR = r.FormValue("to_formats"), r.FormValue("do_ocr")
			req.imageExportMode = r.FormValue("image_export_mode")
		}
		s.mu.Lock()
		s.got = append(s.got, req)
		s.mu.Unlock()
		s.handle(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *server) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.got...)
}

func answering(status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// module is the module on s, with cfg's URL set to s when empty.
func module(s *server, cfg docling.Config, o docling.Options) func(context.Context, []byte, string) (ports.ExtractedText, error) {
	if cfg.URL == "" {
		cfg.URL = s.srv.URL
	}
	o.Config = func() docling.Config { return cfg }
	if o.HTTP == nil {
		o.HTTP = s.srv.Client()
	}
	return docling.Module(o).Extract
}

// logs captures slog's default logger for the test.
func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func code(err error) errcode.Code {
	if c, ok := errcode.As(err); ok {
		return c.Code
	}
	return ""
}

func TestModuleIDAndSupports(t *testing.T) {
	m := docling.Module(docling.Options{})
	if m.ID != "docling" {
		t.Errorf("ID = %q, want docling", m.ID)
	}
	want := map[ports.DocumentType]bool{
		ports.DocumentPDF: true, ports.DocumentImage: true, ports.DocumentOffice: true, ports.DocumentOther: false,
		ports.DocumentEbook: false, "unknown": false,
	}
	for typ, ok := range want {
		if got := m.Supports(typ); got != ok {
			t.Errorf("Supports(%s) = %t, want %t", typ, got, ok)
		}
	}
}

// The toolkit's module reads books too (ADR 0067): an EPUB goes to the
// toolkit's pandoc-server route, any other type to docling-serve.
func TestToolkitSendsBooksToPandoc(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/convert/epub" {
			answering(http.StatusOK, `{"output":"{\"blocks\":[{\"t\":\"Header\",\"c\":[1,[\"\",[],[]],[{\"t\":\"Str\",\"c\":\"One\"}]]},{\"t\":\"Para\",\"c\":[{\"t\":\"Str\",\"c\":\"Text.\"}]}]}","base64":false}`)(w, r)
			return
		}
		answering(http.StatusOK, success)(w, r)
	})
	m := docling.Toolkit(ports.ToolkitSettings{URL: s.srv.URL}, docling.Options{})
	if m.ID != ports.KleiaToolkit || m.Remote || !m.Supports(ports.DocumentEbook) || !m.Supports(ports.DocumentPDF) || m.Supports(ports.DocumentOther) {
		t.Fatalf("module %+v", m)
	}
	var epub bytes.Buffer
	z := zip.NewWriter(&epub)
	_, _ = z.Create("mimetype")
	_ = z.Close()
	book, err := m.Extract(context.Background(), epub.Bytes(), "application/epub+zip")
	if err != nil || len(book.Chapters) != 1 || book.Chapters[0].Title != "One" || book.Chapters[0].Text != "Text." {
		t.Fatalf("book %+v, %v", book, err)
	}
	pdf, err := m.Extract(context.Background(), []byte(content), "application/pdf")
	if err != nil || pdf.Text != markdown {
		t.Fatalf("PDF %+v, %v", pdf, err)
	}
	got := s.requests()
	if len(got) != 2 || got[0].path != "/v1/convert/epub" || got[1].path != "/v1/convert/file" {
		t.Fatalf("requests %+v", got)
	}
}

func TestNoConfigIsNotConfigured(t *testing.T) {
	buf := logs(t)
	for name, o := range map[string]docling.Options{
		"no config":  {},
		"no address": {Config: func() docling.Config { return docling.Config{URL: "  "} }},
	} {
		_, err := docling.Module(o).Extract(context.Background(), []byte(content), "application/pdf")
		if !errors.Is(err, ports.ErrModuleNotConfigured) {
			t.Errorf("%s: err = %v, want ErrModuleNotConfigured", name, err)
		}
	}
	if buf.Len() != 0 {
		t.Errorf("a module not configured logged %q", buf.String())
	}
}

func TestFileNamedFromItsType(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	extract := module(s, docling.Config{}, docling.Options{})
	types := map[string]string{
		"application/pdf": "document.pdf",
		"image/png":       "document.png",
		"IMAGE/JPEG; q=1": "document.jpg",
		"application/vnd.oasis.opendocument.spreadsheet":                            "document.ods",
		"application/vnd.openxmlformats-officedocument.presentationml.presentation": "document.pptx",
		"image/x-unknown": "document",
	}
	for mediaType, name := range types {
		text, err := extract(context.Background(), []byte(content), mediaType)
		if err != nil || text.Text != markdown {
			t.Fatalf("%s: %+v, %v", mediaType, text, err)
		}
		got := s.requests()
		if last := got[len(got)-1].fileName; last != name {
			t.Errorf("%s: sent as %q, want %q", mediaType, last, name)
		}
	}
}

func TestNoKeyNoHeader(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	if _, err := module(s, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if got := s.requests(); len(got) != 1 || got[0].hasKey != "" {
		t.Errorf("requests %+v, want one without X-Api-Key", got)
	}
}

func TestKeyMissingWithoutKeychain(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	_, err := module(s, docling.Config{APIKey: "docling"}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderKeyMissing || len(s.requests()) != 0 {
		t.Errorf("err = %v after %d requests, want provider_key_missing before any", err, len(s.requests()))
	}
}

func TestCancelIsTheContextError(t *testing.T) {
	buf := logs(t)
	started := make(chan struct{})
	s := newServer(t, func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	_, err := module(s, docling.Config{}, docling.Options{})(ctx, []byte(content), "application/pdf")
	if !errors.Is(err, context.Canceled) || code(err) != "" {
		t.Errorf("err = %v, want the bare context error", err)
	}
	if buf.Len() != 0 {
		t.Errorf("a cancel logged %q", buf.String())
	}
}

func TestTimeoutIsUnreachable(t *testing.T) {
	s := newServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	_, err := module(s, docling.Config{}, docling.Options{Timeout: 50 * time.Millisecond})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Errorf("err = %v, want provider_unreachable", err)
	}
}

func TestRedirectRefused(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			answering(http.StatusOK, success)(w, r)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	_, err := module(s, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Errorf("err = %v, want provider_unreachable", err)
	}
	if got := s.requests(); len(got) != 1 {
		t.Errorf("requests %+v, want the redirect not followed", got)
	}
}

func TestOneWarnPerFailureWithoutContentOrKey(t *testing.T) {
	buf := logs(t)
	s := newServer(t, answering(http.StatusInternalServerError, markdown))
	extract := module(s, docling.Config{APIKey: "docling"}, docling.Options{Secrets: keychain{"docling": secret}})
	_, err := extract(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Fatalf("err = %v, want provider_unreachable", err)
	}
	if got := s.requests(); len(got) != 1 || got[0].apiKey != secret {
		t.Errorf("requests %+v, want one, with the key, not retried", got)
	}
	out := buf.String()
	if n := strings.Count(out, "level=WARN"); n != 1 {
		t.Errorf("%d warnings, want 1: %s", n, out)
	}
	for _, want := range []string{"capability=document_analysis", "module=docling", "provider=docling", "code=settings.provider_unreachable", "status=500"} {
		if !strings.Contains(out, want) {
			t.Errorf("the warning %q lacks %s", out, want)
		}
	}
	for _, leak := range []string{secret, "confidential", "Confidential"} {
		if strings.Contains(out, leak) {
			t.Errorf("the warning %q holds %q", out, leak)
		}
	}
}

func TestAnswers(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
		code   errcode.Code
	}{
		{"no status", http.StatusOK, `{"document": {"md_content": "text"}}`, ports.ErrDocumentUnreadable, ""},
		{"null Markdown", http.StatusOK, `{"document": {"md_content": null}, "status": "success"}`, ports.ErrDocumentNoText, ""},
		{"blank Markdown", http.StatusOK, `{"document": {"md_content": " \n"}, "status": "success"}`, ports.ErrDocumentNoText, ""},
		{"too many requests", http.StatusTooManyRequests, `{}`, nil, errcode.SettingsProviderUnreachable},
		{"bad gateway", http.StatusBadGateway, ``, nil, errcode.SettingsProviderUnreachable},
	}
	for _, c := range cases {
		s := newServer(t, answering(c.status, c.body))
		_, err := module(s, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
		if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if code(err) != c.code {
			t.Errorf("%s: code %q, want %q", c.name, code(err), c.code)
		}
	}
}

func TestTooLargeAtTheDefaultLimitBeforeTheUpload(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	_, err := module(s, docling.Config{}, docling.Options{})(context.Background(), make([]byte, docling.DefaultMaxBytes+1), "application/pdf")
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.DocumentAnalysisTooLarge || c.Params["limit"] != "100" || c.Params["unit"] != "mib" {
		t.Fatalf("err = %v, want too_large limit=100 unit=mib", err)
	}
	if !errors.Is(err, ports.ErrDocumentUnreadable) || len(s.requests()) != 0 {
		t.Errorf("err = %v after %d requests, want unreadable before any", err, len(s.requests()))
	}
}

func TestInvalidAddresses(t *testing.T) {
	for _, url := range []string{"ftp://docling.lan", "http://", "docling.lan:5001", "http://docling.lan/?q=1", "http://docling.lan/#x", "http://%zz"} {
		m := docling.Module(docling.Options{Config: func() docling.Config { return docling.Config{URL: url} }})
		if _, err := m.Extract(context.Background(), []byte(content), "application/pdf"); code(err) != errcode.SettingsInvalidURL {
			t.Errorf("%q: err = %v, want settings.invalid_url", url, err)
		}
	}
}

func TestAddressWithAPathAndATrailingSlash(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	_, _ = module(s, docling.Config{URL: s.srv.URL + "/docling/"}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if got := s.requests(); len(got) != 1 || got[0].path != "/docling/v1/convert/file" {
		t.Errorf("requests %+v, want /docling/v1/convert/file", got)
	}
}

func TestAsksForMarkdownWithOCRAndImagePlaceholders(t *testing.T) {
	s := newServer(t, answering(http.StatusOK, success))
	if _, err := module(s, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	got := s.requests()
	if len(got) != 1 || got[0].toFormats != "md" || got[0].doOCR != "true" || got[0].imageExportMode != "placeholder" {
		t.Errorf("requests %+v, want to_formats=md, do_ocr=true, image_export_mode=placeholder", got)
	}
}

func TestTooLargeLimitInWholeMiBRoundedUp(t *testing.T) {
	cases := map[int64]string{1: "1", 1 << 20: "1", 3 << 19: "2", 5<<20 + 1: "6"}
	for maxBytes, limit := range cases {
		s := newServer(t, answering(http.StatusRequestEntityTooLarge, ``))
		_, err := module(s, docling.Config{}, docling.Options{MaxBytes: maxBytes})(context.Background(), []byte{'%'}, "application/pdf")
		c, ok := errcode.As(err)
		if !ok || c.Code != errcode.DocumentAnalysisTooLarge || c.Params["limit"] != limit {
			t.Errorf("MaxBytes %d: err = %v, want too_large limit=%s", maxBytes, err, limit)
		}
	}
}

func TestFailureBodyReadBounded(t *testing.T) {
	// A failed answer far longer than what is read still maps its status.
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		chunk := bytes.Repeat([]byte{'x'}, 64<<10)
		for range 64 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	_, err := module(s, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("err = %v, want provider_unauthorized", err)
	}
}
