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
