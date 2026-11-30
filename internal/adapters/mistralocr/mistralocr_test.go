package mistralocr_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/mistralocr"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The acceptance scenarios (features/documents/mistral-ocr.feature) cover
// the flows through the router; these are the edges they do not reach.

const secret = "mk-secret-unit"

var pdf = []byte("%PDF-1.7\n% unit\n")

type keychain map[ports.SecretRef]string

func (keychain keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := keychain[ref]; ok {
		return value, nil
	}
	return "", ports.ErrSecretNotFound
}

// options are the options of a module on the provider "mistral" at url.
func options(url string) mistralocr.Options {
	provider := ports.ProviderConfig{ID: "mistral", Kind: "openai", BaseURL: url, APIKey: "provider/mistral"}
	return mistralocr.Options{
		Config: func() mistralocr.Config {
			return mistralocr.Config{CapabilityChoice: ports.CapabilityChoice{Provider: "mistral"}}
		},
		Provider: func(id string) (ports.ProviderConfig, bool) { return provider, id == provider.ID },
		Secrets:  keychain{"provider/mistral": secret},
	}
}

// answering is a Mistral that answers every request with status and body,
// counting the requests.
func answering(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		_, _ = io.Copy(io.Discard, request.Body)
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(status)
		_, _ = io.WriteString(writer, body)
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

// capture sends the default logger to a buffer for the test.
func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}

func pagesBody(count int) string {
	pages := make([]string, count)
	for i := range pages {
		pages[i] = fmt.Sprintf(`{"index": %d, "markdown": "page %d"}`, count-1-i, count-1-i)
	}
	return `{"pages": [` + strings.Join(pages, ",") + `]}`
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != code {
		t.Fatalf("error %v, want the code %s", err, code)
	}
}

func TestStatusesGiveTheProviderCodes(t *testing.T) {
	cases := []struct {
		status int
		code   errcode.Code
	}{
		{http.StatusForbidden, errcode.SettingsProviderUnauthorized},
		{http.StatusNotFound, errcode.SettingsProviderUnsupported},
		{http.StatusMethodNotAllowed, errcode.SettingsProviderUnsupported},
		{http.StatusBadGateway, errcode.SettingsProviderUnreachable},
	}
	for _, testCase := range cases {
		t.Run(http.StatusText(testCase.status), func(t *testing.T) {
			logs := capture(t)
			server, calls := answering(t, testCase.status, `{"message": "no"}`)
			_, err := mistralocr.Module(options(server.URL)).Extract(context.Background(), pdf, "application/pdf")
			wantCode(t, err, testCase.code)
			if calls.Load() != 1 {
				t.Fatalf("%d requests, want 1", calls.Load())
			}
			if got := strings.Count(logs.String(), `"code":"`+string(testCase.code)+`"`); got != 1 {
				t.Fatalf("%d warnings with the code, want 1: %s", got, logs)
			}
			if strings.Contains(logs.String(), secret) {
				t.Fatalf("the key was logged: %s", logs)
			}
		})
	}
}

func TestBadRequestIsUnreadable(t *testing.T) {
	capture(t)
	server, _ := answering(t, http.StatusBadRequest, `{"message": "bad"}`)
	_, err := mistralocr.Module(options(server.URL)).Extract(context.Background(), pdf, "application/pdf")
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Fatalf("error %v, want unreadable", err)
	}
}

func TestUndecodableAnswerIsUnreachable(t *testing.T) {
	capture(t)
	server, _ := answering(t, http.StatusOK, `<html>gateway</html>`)
	_, err := mistralocr.Module(options(server.URL)).Extract(context.Background(), pdf, "application/pdf")
	wantCode(t, err, errcode.SettingsProviderUnreachable)
}

func TestDialFailureIsUnreachable(t *testing.T) {
	logs := capture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	_, err = mistralocr.Module(options("http://"+address+"/v1")).Extract(context.Background(), pdf, "application/pdf")
	wantCode(t, err, errcode.SettingsProviderUnreachable)
	if !strings.Contains(logs.String(), `"module":"mistral_ocr"`) {
		t.Fatalf("no warning: %s", logs)
	}
}

func TestTimeoutIsUnreachable(t *testing.T) {
	capture(t)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	options := options(server.URL)
	options.Timeout = 50 * time.Millisecond
	_, err := mistralocr.Module(options).Extract(context.Background(), pdf, "application/pdf")
	wantCode(t, err, errcode.SettingsProviderUnreachable)
}

func TestCancellationIsNotLogged(t *testing.T) {
	logs := capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	arrived, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(arrived)
		<-release
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(release) })
	go func() { <-arrived; cancel() }()
	_, err := mistralocr.Module(options(server.URL)).Extract(ctx, pdf, "application/pdf")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want the cancellation", err)
	}
	if logs.Len() != 0 {
		t.Fatalf("a cancellation was logged: %s", logs)
	}
}

func TestRedirectsAreRefused(t *testing.T) {
	capture(t)
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	t.Cleanup(other.Close)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, other.URL+"/ocr", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)
	options := options(server.URL)
	options.HTTP = &http.Client{}
	_, err := mistralocr.Module(options).Extract(context.Background(), pdf, "application/pdf")
	wantCode(t, err, errcode.SettingsProviderUnreachable)
	if elsewhere.Load() != 0 {
		t.Fatal("the redirect was followed")
	}
	if options.HTTP.CheckRedirect != nil {
		t.Fatal("the injected client was changed")
	}
}

func TestDefaultLimits(t *testing.T) {
	capture(t)
	server, calls := answering(t, http.StatusOK, pagesBody(mistralocr.DefaultMaxPages+1))
	module := mistralocr.Module(options(server.URL))

	big := make([]byte, mistralocr.DefaultMaxBytes+1)
	_, err := module.Extract(context.Background(), big, "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge)
	if coded, _ := errcode.As(err); coded.Params["limit"] != "50" || coded.Params["unit"] != "mib" || calls.Load() != 0 {
		t.Fatalf("params %v after %d requests, want limit=50 unit=mib before any", coded.Params, calls.Load())
	}

	_, err = module.Extract(context.Background(), pdf, "application/pdf")
	wantCode(t, err, errcode.DocumentAnalysisTooLarge)
	if coded, _ := errcode.As(err); coded.Params["limit"] != "1000" || coded.Params["unit"] != "pages" {
		t.Fatalf("params %v, want limit=1000 unit=pages", coded.Params)
	}
	if !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Fatalf("error %v does not wrap unreadable", err)
	}
}

func TestPagesComeInTheirOrder(t *testing.T) {
	server, _ := answering(t, http.StatusOK, pagesBody(3))
	got, err := mistralocr.Module(options(server.URL)).Extract(context.Background(), pdf, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.Pages, "|") != "page 0|page 1|page 2" || got.Text != "page 0\n\npage 1\n\npage 2" {
		t.Fatalf("pages %q, text %q", got.Pages, got.Text)
	}
}

func TestSupportsPDFAndImagesOnly(t *testing.T) {
	module := mistralocr.Module(mistralocr.Options{})
	if module.ID != "mistral_ocr" {
		t.Fatalf("id %q", module.ID)
	}
	for documentType, want := range map[ports.DocumentType]bool{
		ports.DocumentPDF: true, ports.DocumentImage: true,
		ports.DocumentOffice: false, ports.DocumentOther: false,
	} {
		if module.Supports(documentType) != want {
			t.Errorf("Supports(%s) = %v, want %v", documentType, !want, want)
		}
	}
}

func TestNoChoiceIsNotConfigured(t *testing.T) {
	_, err := mistralocr.Module(mistralocr.Options{}).Extract(context.Background(), pdf, "application/pdf")
	if !errors.Is(err, ports.ErrModuleNotConfigured) {
		t.Fatalf("error %v, want not configured", err)
	}
}

func TestAnotherTypeIsNotSent(t *testing.T) {
	server, calls := answering(t, http.StatusOK, pagesBody(1))
	_, err := mistralocr.Module(options(server.URL)).Extract(context.Background(), []byte("hello"), "text/plain")
	if !errors.Is(err, ports.ErrModuleNotConfigured) || calls.Load() != 0 {
		t.Fatalf("error %v after %d requests", err, calls.Load())
	}
}

type failingLedger struct{}

func (failingLedger) RecordUsage(context.Context, ports.UsageRecord) error {
	return errors.New("disk full")
}

func (failingLedger) UsageTotals(context.Context, ports.UsageQuery) ([]ports.UsageTotal, error) {
	return nil, nil
}

func TestAFailingLedgerKeepsTheText(t *testing.T) {
	logs := capture(t)
	server, _ := answering(t, http.StatusOK, pagesBody(1))
	options := options(server.URL)
	options.Ledger = failingLedger{}
	got, err := mistralocr.Module(options).Extract(context.Background(), pdf, "application/pdf")
	if err != nil || got.Text != "page 0" {
		t.Fatalf("text %q, error %v", got.Text, err)
	}
	if !strings.Contains(logs.String(), "usage not recorded") {
		t.Fatalf("no warning: %s", logs)
	}
}
