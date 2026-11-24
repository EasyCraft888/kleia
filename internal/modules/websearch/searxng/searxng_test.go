package searxng

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// roundTrip adapts a function to http.RoundTripper.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newAdapter(t *testing.T, base string, rt http.RoundTripper) *Adapter {
	t.Helper()
	a, err := New(Config{BaseURL: func() string { return base }, HTTPClient: &http.Client{Transport: rt}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func reply(code int, body string) roundTrip {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}
}

func noCall(t *testing.T) roundTrip {
	return func(*http.Request) (*http.Response, error) {
		t.Error("unexpected HTTP call")
		return nil, errors.New("unexpected")
	}
}

func replay(file string) http.RoundTripper {
	return &cassette.Transport{Path: "testdata/" + file}
}

func search(a *Adapter, text string, n int) ([]ports.WebResult, error) {
	return a.Search(context.Background(), ports.WebQuery{Text: text, MaxResults: n})
}

func TestNew(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("New accepted a config without a base URL source")
	}
	a, err := New(Config{BaseURL: func() string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	if a.cfg.HTTPClient != http.DefaultClient {
		t.Errorf("default client %v", a.cfg.HTTPClient)
	}
}

func TestRequestShape(t *testing.T) {
	var got *http.Request
	a := newAdapter(t, "https://search.example.org/searx/", roundTrip(func(r *http.Request) (*http.Response, error) {
		got = r
		return reply(200, `{"results":[]}`)(r)
	}))
	if _, err := search(a, "go & hexagons", 0); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet {
		t.Errorf("method %s, want GET", got.Method)
	}
	if got.URL.Host != "search.example.org" || got.URL.Path != "/searx/search" {
		t.Errorf("url %s, want …/searx/search on the instance", got.URL)
	}
	if q := got.URL.Query(); q.Get("q") != "go & hexagons" || q.Get("format") != "json" {
		t.Errorf("query %s", got.URL.RawQuery)
	}
	if got.Header.Get("Accept") != "application/json" {
		t.Errorf("accept %q", got.Header.Get("Accept"))
	}
}

func TestBaseURLReadOnEverySearch(t *testing.T) {
	base := "http://localhost:8080"
	var hosts []string
	a, err := New(Config{
		BaseURL: func() string { return base },
		HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL.Host)
			return reply(200, `{"results":[]}`)(r)
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = search(a, "a", 0)
	base = "http://127.0.0.1:8888"
	_, _ = search(a, "a", 0)
	if strings.Join(hosts, ",") != "localhost:8080,127.0.0.1:8888" {
		t.Errorf("hosts %v", hosts)
	}
}

func TestNotConfigured(t *testing.T) {
	for _, base := range []string{"", "   ", "localhost:8080", "ftp://example.org", "http://", "::bad"} {
		_, err := search(newAdapter(t, base, noCall(t)), "query", 0)
		if !errors.Is(err, ports.ErrWebSearchNotConfigured) {
			t.Errorf("base %q: error %v, want not configured", base, err)
		}
	}
}

func TestEmptyQuery(t *testing.T) {
	if _, err := search(newAdapter(t, "http://localhost:8080", noCall(t)), " ", 0); err == nil {
		t.Error("an empty query was accepted")
	}
}

func TestResultsCapped(t *testing.T) {
	cases := map[int]int{0: 5, -1: 5, 2: 2, 6: 6, 50: 6}
	for asked, want := range cases {
		res, err := search(newAdapter(t, "http://localhost:8080", replay("search_ok.cassette")), "hexagonal architecture", asked)
		if err != nil {
			t.Fatal(err)
		}
		if len(res) != want {
			t.Errorf("asked %d: %d results, want %d", asked, len(res), want)
		}
	}
	res, _ := search(newAdapter(t, "http://localhost:8080", replay("search_ok.cassette")), "hexagonal architecture", 1)
	want := ports.WebResult{
		Title:   "Hexagonal architecture (software)",
		URL:     "https://en.wikipedia.org/wiki/Hexagonal_architecture_(software)",
		Snippet: "The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design.",
	}
	if len(res) != 1 || res[0] != want {
		t.Errorf("results %+v, want %+v", res, want)
	}
}

func TestStatusErrors(t *testing.T) {
	cases := map[string]error{
		"json_disabled.cassette": ports.ErrWebSearchUnauthorized,
		"rate_limited.cassette":  ports.ErrWebSearchRateLimited,
		"server_error.cassette":  ports.ErrWebSearchUnavailable,
	}
	for file, want := range cases {
		_, err := search(newAdapter(t, "http://localhost:8080", replay(file)), "q", 0)
		if !errors.Is(err, want) {
			t.Errorf("%s: error %v, want %v", file, err, want)
		}
	}
	if _, err := search(newAdapter(t, "http://localhost:8080", reply(401, "")), "q", 0); !errors.Is(err, ports.ErrWebSearchUnauthorized) {
		t.Errorf("401: %v", err)
	}
}

func TestUnreadableResponses(t *testing.T) {
	failing := roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") })
	bodies := map[string]http.RoundTripper{
		"network":  failing,
		"not json": reply(200, "<html>"),
		"too big":  reply(200, `{"results":[`+strings.Repeat(" ", maxResponseBytes)+`]}`),
		"broken": roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(errReader{})}, nil
		}),
	}
	for name, rt := range bodies {
		_, err := search(newAdapter(t, "http://localhost:8080", rt), "q", 0)
		if !errors.Is(err, ports.ErrWebSearchUnavailable) {
			t.Errorf("%s: error %v, want unavailable", name, err)
		}
	}
}

func TestRequestBuildFailure(t *testing.T) {
	//nolint:staticcheck // a nil context makes the request fail to build
	_, err := newAdapter(t, "http://localhost:8080", noCall(t)).Search(nil, ports.WebQuery{Text: "q"})
	if err == nil {
		t.Error("a nil context was accepted")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("reset") }
