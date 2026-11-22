package tavily

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

const ref = ports.SecretRef("websearch/tavily")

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

func TestNewRefusals(t *testing.T) {
	cases := map[string]struct {
		s   ports.Secrets
		ref ports.SecretRef
	}{
		"nil vault":   {nil, ref},
		"empty ref":   {secrets{}, ""},
		"invalid ref": {secrets{}, "tvly-pasted-Key"},
	}
	for name, c := range cases {
		if _, err := New(c.s, Config{APIKey: c.ref}); err == nil {
			t.Errorf("%s: New accepted it", name)
		}
	}
}

func TestNewDefaults(t *testing.T) {
	a, err := New(secrets{}, Config{APIKey: ref})
	if err != nil {
		t.Fatal(err)
	}
	if a.cfg.BaseURL != DefaultBaseURL || a.cfg.HTTPClient != http.DefaultClient {
		t.Errorf("defaults %+v", a.cfg)
	}
}

func TestRequestShape(t *testing.T) {
	var got map[string]any
	var auth, path, method string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), "tvly-secret") {
			t.Errorf("key in body %s", raw)
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Errorf("body %s: %v", raw, err)
		}
		_, _ = io.WriteString(w, `{"results":[{"title":"T","url":"https://u","content":"C","score":1}]}`)
	}))
	defer srv.Close()
	a, err := New(secrets{key: "tvly-secret"}, Config{APIKey: ref, BaseURL: srv.URL + "/", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Search(context.Background(), ports.WebQuery{Text: "go", MaxResults: 3})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/search" || auth != "Bearer tvly-secret" {
		t.Errorf("request %s %s auth %q", method, path, auth)
	}
	if len(got) != 2 || got["query"] != "go" || got["max_results"] != float64(3) {
		t.Errorf("body %v, want only query and max_results", got)
	}
	if len(res) != 1 || res[0] != (ports.WebResult{Title: "T", URL: "https://u", Snippet: "C"}) {
		t.Errorf("results %+v", res)
	}
}

func TestMaxResults(t *testing.T) {
	for in, want := range map[int]int{-1: 5, 0: 5, 1: 1, 10: 10, 11: 10} {
		if got := maxResults(in); got != want {
			t.Errorf("maxResults(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestQueryRefusedWithoutCall(t *testing.T) {
	a := newAdapter(t, secrets{key: "k"}, noCall(t))
	for _, text := range []string{"", "  \t\n"} {
		if _, err := a.Search(context.Background(), ports.WebQuery{Text: text}); err == nil {
			t.Errorf("query %q accepted", text)
		}
	}
}

func TestKeyErrors(t *testing.T) {
	boom := errors.New("vault locked")
	cases := map[string]struct {
		s    secrets
		want error
	}{
		"not found": {secrets{err: fmt.Errorf("keyring: %s: %w", ref, ports.ErrSecretNotFound)}, ports.ErrSecretNotFound},
		"empty key": {secrets{}, ports.ErrSecretNotFound},
		"other":     {secrets{err: boom}, boom},
	}
	for name, c := range cases {
		a := newAdapter(t, c.s, noCall(t))
		_, err := a.Search(context.Background(), ports.WebQuery{Text: "go"})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: error %v, want %v", name, err, c.want)
		}
	}
}

func TestFailures(t *testing.T) {
	cases := map[string]struct {
		rt   roundTrip
		want error
	}{
		"401":        {reply(401, `{}`), ports.ErrWebSearchUnauthorized},
		"403":        {reply(403, `{}`), ports.ErrWebSearchUnauthorized},
		"429":        {reply(429, `{}`), ports.ErrWebSearchRateLimited},
		"400":        {reply(400, `{}`), ports.ErrWebSearchUnavailable},
		"500":        {reply(500, `{}`), ports.ErrWebSearchUnavailable},
		"unreadable": {reply(200, `not json`), ports.ErrWebSearchUnavailable},
		"network": {func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		}, ports.ErrWebSearchUnavailable},
	}
	for name, c := range cases {
		a := newAdapter(t, secrets{key: "k"}, c.rt)
		_, err := a.Search(context.Background(), ports.WebQuery{Text: "go"})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: error %v, want %v", name, err, c.want)
		}
	}
}

// A valid response padded past the limit is refused, not decoded.
func TestOversizedResponse(t *testing.T) {
	body := `{"results":[]}` + strings.Repeat(" ", maxResponseBytes)
	a := newAdapter(t, secrets{key: "k"}, reply(200, body))
	_, err := a.Search(context.Background(), ports.WebQuery{Text: "go"})
	if !errors.Is(err, ports.ErrWebSearchUnavailable) {
		t.Errorf("error %v, want %v", err, ports.ErrWebSearchUnavailable)
	}
}

func TestInvalidBaseURL(t *testing.T) {
	a, err := New(secrets{key: "k"}, Config{APIKey: ref, BaseURL: "://bad"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Search(context.Background(), ports.WebQuery{Text: "go"}); err == nil {
		t.Error("invalid base URL accepted")
	}
}
