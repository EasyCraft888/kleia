package docling_test

import (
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

func (keychain keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := keychain[ref]; ok {
		return value, nil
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
	httpServer *httptest.Server
	mu         sync.Mutex
	got        []request
	handle     func(writer http.ResponseWriter, request *http.Request)
}

func newServer(t *testing.T, handle func(writer http.ResponseWriter, request *http.Request)) *server {
	t.Helper()
	server := &server{handle: handle}
	server.httpServer = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, incoming *http.Request) {
		request := request{path: incoming.URL.Path, apiKey: incoming.Header.Get("X-Api-Key")}
		if _, ok := incoming.Header["X-Api-Key"]; ok {
			request.hasKey = "yes"
		}
		if incoming.URL.Path == "/v1/convert/file" {
			if _, header, err := incoming.FormFile("files"); err == nil {
				request.fileName = header.Filename
			}
			request.toFormats, request.doOCR = incoming.FormValue("to_formats"), incoming.FormValue("do_ocr")
			request.imageExportMode = incoming.FormValue("image_export_mode")
		}
		server.mu.Lock()
		server.got = append(server.got, request)
		server.mu.Unlock()
		server.handle(writer, incoming)
	}))
	t.Cleanup(server.httpServer.Close)
	return server
}

func (server *server) requests() []request {
	server.mu.Lock()
	defer server.mu.Unlock()
	return append([]request(nil), server.got...)
}

func answering(status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, body)
	}
}

// module is the module on server, with config's URL set to server when empty.
func module(server *server, config docling.Config, options docling.Options) func(context.Context, []byte, string) (ports.ExtractedText, error) {
	if config.URL == "" {
		config.URL = server.httpServer.URL
	}
	options.Config = func() docling.Config { return config }
	if options.HTTP == nil {
		options.HTTP = server.httpServer.Client()
	}
	return docling.Module(options).Extract
}

// logs captures slog's default logger for the test.
func logs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}

func code(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestModuleIDAndSupports(t *testing.T) {
	module := docling.Module(docling.Options{})
	if module.ID != "docling" {
		t.Errorf("ID = %q, want docling", module.ID)
	}
	want := map[ports.DocumentType]bool{
		ports.DocumentPDF: true, ports.DocumentImage: true, ports.DocumentOffice: true, ports.DocumentOther: false,
		ports.DocumentEbook: false, "unknown": false,
	}
	for documentType, ok := range want {
		if got := module.Supports(documentType); got != ok {
			t.Errorf("Supports(%s) = %t, want %t", documentType, got, ok)
		}
	}
}

// The toolkit gateway's Documents upstream is docling-serve at a fixed
// address, with no key, its failures named as asked.
func TestExtractorOnAFixedAddress(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	extractor := docling.Extractor(server.httpServer.URL, docling.Options{ID: ports.KleiaToolkit})
	pdf, err := extractor.Extract(context.Background(), []byte(content), "application/pdf")
	if err != nil || pdf.Text != markdown {
		t.Fatalf("PDF %+v, %v", pdf, err)
	}
	if got := server.requests(); len(got) != 1 || got[0].path != "/v1/convert/file" || got[0].apiKey != "" {
		t.Fatalf("requests %+v", got)
	}
	_, err = docling.Extractor("ftp://nowhere", docling.Options{ID: ports.KleiaToolkit}).Extract(context.Background(), []byte(content), "application/pdf")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidURL {
		t.Fatalf("an invalid address: %v", err)
	}
}

func TestNoConfigIsNotConfigured(t *testing.T) {
	buffer := logs(t)
	for name, options := range map[string]docling.Options{
		"no config":  {},
		"no address": {Config: func() docling.Config { return docling.Config{URL: "  "} }},
	} {
		_, err := docling.Module(options).Extract(context.Background(), []byte(content), "application/pdf")
		if !errors.Is(err, ports.ErrModuleNotConfigured) {
			t.Errorf("%s: err = %v, want ErrModuleNotConfigured", name, err)
		}
	}
	if buffer.Len() != 0 {
		t.Errorf("a module not configured logged %q", buffer.String())
	}
}

func TestFileNamedFromItsType(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	extract := module(server, docling.Config{}, docling.Options{})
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
		got := server.requests()
		if last := got[len(got)-1].fileName; last != name {
			t.Errorf("%s: sent as %q, want %q", mediaType, last, name)
		}
	}
}

func TestNoKeyNoHeader(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	if _, err := module(server, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if got := server.requests(); len(got) != 1 || got[0].hasKey != "" {
		t.Errorf("requests %+v, want one without X-Api-Key", got)
	}
}

func TestKeyMissingWithoutKeychain(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	_, err := module(server, docling.Config{APIKey: "docling"}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderKeyMissing || len(server.requests()) != 0 {
		t.Errorf("err = %v after %d requests, want provider_key_missing before any", err, len(server.requests()))
	}
}

func TestCancelIsTheContextError(t *testing.T) {
	buffer := logs(t)
	started := make(chan struct{})
	server := newServer(t, func(_ http.ResponseWriter, request *http.Request) {
		close(started)
		<-request.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	_, err := module(server, docling.Config{}, docling.Options{})(ctx, []byte(content), "application/pdf")
	if !errors.Is(err, context.Canceled) || code(err) != "" {
		t.Errorf("err = %v, want the bare context error", err)
	}
	if buffer.Len() != 0 {
		t.Errorf("a cancel logged %q", buffer.String())
	}
}

func TestTimeoutIsUnreachable(t *testing.T) {
	server := newServer(t, func(_ http.ResponseWriter, request *http.Request) { <-request.Context().Done() })
	_, err := module(server, docling.Config{}, docling.Options{Timeout: 50 * time.Millisecond})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Errorf("err = %v, want provider_unreachable", err)
	}
}

func TestRedirectRefused(t *testing.T) {
	server := newServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/elsewhere" {
			answering(http.StatusOK, success)(writer, request)
			return
		}
		http.Redirect(writer, request, "/elsewhere", http.StatusTemporaryRedirect)
	})
	_, err := module(server, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Errorf("err = %v, want provider_unreachable", err)
	}
	if got := server.requests(); len(got) != 1 {
		t.Errorf("requests %+v, want the redirect not followed", got)
	}
}

func TestOneWarnPerFailureWithoutContentOrKey(t *testing.T) {
	buffer := logs(t)
	server := newServer(t, answering(http.StatusInternalServerError, markdown))
	extract := module(server, docling.Config{APIKey: "docling"}, docling.Options{Secrets: keychain{"docling": secret}})
	_, err := extract(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnreachable {
		t.Fatalf("err = %v, want provider_unreachable", err)
	}
	if got := server.requests(); len(got) != 1 || got[0].apiKey != secret {
		t.Errorf("requests %+v, want one, with the key, not retried", got)
	}
	out := buffer.String()
	if count := strings.Count(out, "level=WARN"); count != 1 {
		t.Errorf("%d warnings, want 1: %s", count, out)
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
	for _, testCase := range cases {
		server := newServer(t, answering(testCase.status, testCase.body))
		_, err := module(server, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
		if testCase.want != nil && !errors.Is(err, testCase.want) {
			t.Errorf("%s: err = %v, want %v", testCase.name, err, testCase.want)
		}
		if code(err) != testCase.code {
			t.Errorf("%s: code %q, want %q", testCase.name, code(err), testCase.code)
		}
	}
}

func TestTooLargeAtTheDefaultLimitBeforeTheUpload(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	_, err := module(server, docling.Config{}, docling.Options{})(context.Background(), make([]byte, docling.DefaultMaxBytes+1), "application/pdf")
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.DocumentAnalysisTooLarge || coded.Params["limit"] != "100" || coded.Params["unit"] != "mib" {
		t.Fatalf("err = %v, want too_large limit=100 unit=mib", err)
	}
	if !errors.Is(err, ports.ErrDocumentUnreadable) || len(server.requests()) != 0 {
		t.Errorf("err = %v after %d requests, want unreadable before any", err, len(server.requests()))
	}
}

func TestInvalidAddresses(t *testing.T) {
	for _, url := range []string{"ftp://docling.lan", "http://", "docling.lan:5001", "http://docling.lan/?q=1", "http://docling.lan/#x", "http://%zz"} {
		module := docling.Module(docling.Options{Config: func() docling.Config { return docling.Config{URL: url} }})
		if _, err := module.Extract(context.Background(), []byte(content), "application/pdf"); code(err) != errcode.SettingsInvalidURL {
			t.Errorf("%q: err = %v, want settings.invalid_url", url, err)
		}
	}
}

func TestAddressWithAPathAndATrailingSlash(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	_, _ = module(server, docling.Config{URL: server.httpServer.URL + "/docling/"}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if got := server.requests(); len(got) != 1 || got[0].path != "/docling/v1/convert/file" {
		t.Errorf("requests %+v, want /docling/v1/convert/file", got)
	}
}

func TestAsksForMarkdownWithOCRAndImagePlaceholders(t *testing.T) {
	server := newServer(t, answering(http.StatusOK, success))
	if _, err := module(server, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	got := server.requests()
	if len(got) != 1 || got[0].toFormats != "md" || got[0].doOCR != "true" || got[0].imageExportMode != "placeholder" {
		t.Errorf("requests %+v, want to_formats=md, do_ocr=true, image_export_mode=placeholder", got)
	}
}

func TestTooLargeLimitInWholeMiBRoundedUp(t *testing.T) {
	cases := map[int64]string{1: "1", 1 << 20: "1", 3 << 19: "2", 5<<20 + 1: "6"}
	for maxBytes, limit := range cases {
		server := newServer(t, answering(http.StatusRequestEntityTooLarge, ``))
		_, err := module(server, docling.Config{}, docling.Options{MaxBytes: maxBytes})(context.Background(), []byte{'%'}, "application/pdf")
		coded, ok := errcode.As(err)
		if !ok || coded.Code != errcode.DocumentAnalysisTooLarge || coded.Params["limit"] != limit {
			t.Errorf("MaxBytes %d: err = %v, want too_large limit=%s", maxBytes, err, limit)
		}
	}
}

func TestFailureBodyReadBounded(t *testing.T) {
	// A failed answer far longer than what is read still maps its status.
	server := newServer(t, func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
		chunk := bytes.Repeat([]byte{'x'}, 64<<10)
		for range 64 {
			if _, err := writer.Write(chunk); err != nil {
				return
			}
		}
	})
	_, err := module(server, docling.Config{}, docling.Options{})(context.Background(), []byte(content), "application/pdf")
	if code(err) != errcode.SettingsProviderUnauthorized {
		t.Errorf("err = %v, want provider_unauthorized", err)
	}
}
