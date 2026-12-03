package cassette_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
)

func TestRecordThenReplay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		_, _ = io.WriteString(w, "data: {\"x\":1}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "flux.cassette")
	tr := &cassette.Transport{Path: path}

	t.Setenv(cassette.RecordEnv, "1")
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	recorded, _ := io.ReadAll(resp.Body)
	for _, f := range []string{path, strings.TrimSuffix(path, ".cassette") + ".request.json"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "secret") {
			t.Errorf("%s contains the key", f)
		}
	}

	t.Setenv(cassette.RecordEnv, "")
	srv.Close() // replay does not access the network
	req, _ = http.NewRequest(http.MethodPost, "http://injoignable.invalid/v1/chat/completions", nil)
	resp, err = tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	replayed, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" || string(replayed) != string(recorded) {
		t.Errorf("rejeu = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), replayed)
	}
}

func TestMissingCassette(t *testing.T) {
	t.Setenv(cassette.RecordEnv, "")
	tr := &cassette.Transport{Path: filepath.Join(t.TempDir(), "absente.cassette")}
	req, _ := http.NewRequest(http.MethodGet, "http://x.invalid", nil)
	if _, err := tr.RoundTrip(req); err == nil || !strings.Contains(err.Error(), cassette.RecordEnv) {
		t.Errorf("error = %v", err)
	}
}

// A cassette keeps the Retry-After header of a response, and only it: an
// authentication or a tracking header is never recorded.
func TestRecordedHeaders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.Header().Set("Retry-After", "30")
		writer.Header().Set("Set-Cookie", "session=secret")
		writer.Header().Set("Request-Id", "req_tracked")
		writer.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(writer, `{"error":{"type":"rate_limit_error"}}`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "rate_limited.cassette")
	transport := &cassette.Transport{Path: path}

	t.Setenv(cassette.RecordEnv, "1")
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/messages", strings.NewReader(`{}`))
	if _, err := transport.RoundTrip(request); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "HTTP 429 application/json\nRetry-After: 30\n\n{"; !strings.HasPrefix(string(data), want) {
		t.Errorf("cassette = %q, expected to start with %q", data, want)
	}
	for _, kept := range []string{"secret", "req_tracked"} {
		if strings.Contains(string(data), kept) {
			t.Errorf("the cassette keeps %q: %q", kept, data)
		}
	}

	t.Setenv(cassette.RecordEnv, "")
	server.Close()
	request, _ = http.NewRequest(http.MethodPost, "http://unreachable.invalid/v1/messages", nil)
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusTooManyRequests || response.Header.Get("Retry-After") != "30" ||
		response.Header.Get("Content-Type") != "application/json" || !strings.HasPrefix(string(body), `{"error"`) {
		t.Errorf("replay = %d %v %q", response.StatusCode, response.Header, body)
	}
}

// A header line without a name is an invalid cassette.
func TestInvalidHeaderLine(t *testing.T) {
	t.Setenv(cassette.RecordEnv, "")
	path := filepath.Join(t.TempDir(), "invalid.cassette")
	if err := os.WriteFile(path, []byte("HTTP 429 application/json\nno colon here\n\n{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, "http://unreachable.invalid", nil)
	if _, err := (&cassette.Transport{Path: path}).RoundTrip(request); err == nil {
		t.Error("a header line without a name was replayed")
	}
}
