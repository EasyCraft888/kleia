package brave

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

const ref = ports.SecretRef("module/websearch/brave_api_key")

// secrets is a vault double returning a fixed key or error.
type secrets struct {
	key string
	err error
}

func (s secrets) Get(context.Context, ports.SecretRef) (string, error) { return s.key, s.err }

// roundTrip adapts a function to http.RoundTripper.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newAdapter(t *testing.T, s ports.Secrets, rt http.RoundTripper) *Adapter {
	t.Helper()
	a, err := New(s, Config{APIKey: ref, HTTPClient: &http.Client{Transport: rt}})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func replay(file string) http.RoundTripper {
	return &cassette.Transport{Path: "testdata/" + file}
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

func search(a *Adapter, text string, n int) ([]ports.WebResult, error) {
	return a.Search(context.Background(), ports.WebQuery{Text: text, MaxResults: n})
}

func TestNewRefusals(t *testing.T) {
	cases := map[string]struct {
		s   ports.Secrets
		ref ports.SecretRef
	}{
		"nil vault":   {nil, ref},
		"empty ref":   {secrets{}, ""},
		"invalid ref": {secrets{}, "BSA-pasted-Key"},
	}
	for name, c := range cases {
		if _, err := New(c.s, Config{APIKey: c.ref}); err == nil {
			t.Errorf("%s: New accepted it", name)
		}
	}
}

func TestNewDefaults(t *testing.T) {
	a, err := New(secrets{}, Config{APIKey: ref, BaseURL: "https://brave.test/"})
	if err != nil {
		t.Fatal(err)
	}
	if a.cfg.BaseURL != "https://brave.test" || a.cfg.HTTPClient != http.DefaultClient {
		t.Errorf("config %+v", a.cfg)
	}
	a, _ = New(secrets{}, Config{APIKey: ref})
	if a.cfg.BaseURL != DefaultBaseURL {
		t.Errorf("base %q", a.cfg.BaseURL)
	}
}

func TestRequestShape(t *testing.T) {
	var got *http.Request
	a := newAdapter(t, secrets{key: "BSA-key"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		got = r
		return reply(200, `{"web":{"results":[]}}`)(r)
	}))
	if _, err := search(a, "go & hexagons", 7); err != nil {
		t.Fatal(err)
	}
	if got.Method != http.MethodGet || got.URL.Host != "api.search.brave.com" || got.URL.Path != "/res/v1/web/search" {
		t.Errorf("request %s %s", got.Method, got.URL)
	}
	if q := got.URL.Query(); q.Get("q") != "go & hexagons" || q.Get("count") != "7" || len(q) != 2 {
		t.Errorf("query %s", got.URL.RawQuery)
	}
	if got.Header.Get("X-Subscription-Token") != "BSA-key" || got.Header.Get("Accept") != "application/json" {
		t.Errorf("headers %v", got.Header)
	}
	if strings.Contains(got.URL.String(), "BSA-key") {
		t.Error("the key is in the URL")
	}
}

func TestCount(t *testing.T) {
	for asked, want := range map[int]string{0: "5", -2: "5", 3: "3", 25: "10"} {
		var count string
		a := newAdapter(t, secrets{key: "k"}, roundTrip(func(r *http.Request) (*http.Response, error) {
			count = r.URL.Query().Get("count")
			return reply(200, `{}`)(r)
		}))
		if _, err := search(a, "q", asked); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Errorf("asked %d: count %s, want %s", asked, count, want)
		}
	}
}

func TestResultsInPlainText(t *testing.T) {
	res, err := search(newAdapter(t, secrets{key: "k"}, replay("search_ok.cassette")), "hexagonal architecture", 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []ports.WebResult{
		{
			Title:   "Hexagonal architecture (software) - Wikipedia",
			URL:     "https://en.wikipedia.org/wiki/Hexagonal_architecture_(software)",
			Snippet: "The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design.",
		},
		{Title: "Ports & Adapters Architecture", URL: "https://alistair.cockburn.us/hexagonal-architecture/",
			Snippet: "Allow an application to equally be driven by users, programs, automated test or batch scripts."},
		{Title: "Hexagonal Architecture in Go", URL: "https://example.org/go-hexagonal",
			Snippet: "A practical guide to ports and adapters with Go interfaces <not a tag>."},
	}
	if len(res) != len(want) {
		t.Fatalf("results %+v", res)
	}
	for i := range want {
		if res[i] != want[i] {
			t.Errorf("result %d: %+v, want %+v", i, res[i], want[i])
		}
	}
	if res, _ := search(newAdapter(t, secrets{key: "k"}, replay("search_ok.cassette")), "q", 2); len(res) != 2 {
		t.Errorf("%d results, want at most 2", len(res))
	}
}

func TestKeyFailures(t *testing.T) {
	for name, s := range map[string]secrets{
		"missing": {err: ports.ErrSecretNotFound},
		"empty":   {key: ""},
	} {
		if _, err := search(newAdapter(t, s, noCall(t)), "q", 0); !errors.Is(err, ports.ErrSecretNotFound) {
			t.Errorf("%s: %v, want secret not found", name, err)
		}
	}
	vaultDown := errors.New("keychain locked")
	if _, err := search(newAdapter(t, secrets{err: vaultDown}, noCall(t)), "q", 0); !errors.Is(err, vaultDown) {
		t.Errorf("vault error: %v", err)
	}
	if _, err := search(newAdapter(t, secrets{key: "k"}, noCall(t)), "  ", 0); err == nil {
		t.Error("an empty query was accepted")
	}
}

func TestStatusErrors(t *testing.T) {
	cases := map[string]struct {
		rt   http.RoundTripper
		want error
	}{
		"invalid token": {replay("unauthorized.cassette"), ports.ErrWebSearchUnauthorized},
		"rate limited":  {replay("rate_limited.cassette"), ports.ErrWebSearchRateLimited},
		"server error":  {replay("server_error.cassette"), ports.ErrWebSearchUnavailable},
		"401":           {reply(401, ""), ports.ErrWebSearchUnauthorized},
		"403":           {reply(403, ""), ports.ErrWebSearchUnauthorized},
		"other 422":     {reply(422, `{"error":{"code":"VALIDATION"}}`), ports.ErrWebSearchUnavailable},
		"not json":      {reply(200, "<html>"), ports.ErrWebSearchUnavailable},
		"too big":       {reply(200, strings.Repeat(" ", maxResponseBytes+1)), ports.ErrWebSearchUnavailable},
		"broken": {roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(errReader{})}, nil
		}), ports.ErrWebSearchUnavailable},
		"network": {roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("refused") }), ports.ErrWebSearchUnavailable},
	}
	for name, c := range cases {
		if _, err := search(newAdapter(t, secrets{key: "k"}, c.rt), "q", 0); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func TestRequestBuildFailure(t *testing.T) {
	//nolint:staticcheck // a nil context makes the request fail to build
	if _, err := newAdapter(t, secrets{key: "k"}, noCall(t)).Search(nil, ports.WebQuery{Text: "q"}); err == nil {
		t.Error("a nil context was accepted")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("reset") }
