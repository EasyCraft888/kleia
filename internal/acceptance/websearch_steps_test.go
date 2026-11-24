package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/modules/websearch/tavily"
	"github.com/easycraft/kleia/internal/ports"
)

// Web search steps (E9-1): the Tavily adapter behind the ports.WebSearch
// port, replaying Tavily responses from testdata/ through an in-memory
// transport that keeps the requests it received. No network, no real key.

// tavilyTestdata holds the recorded Tavily responses.
const tavilyTestdata = "../modules/websearch/tavily/testdata"

// webSearchFailures maps the failures a scenario names to the port sentinels.
var webSearchFailures = map[string]error{
	"unauthorized": ports.ErrWebSearchUnauthorized,
	"rate limited": ports.ErrWebSearchRateLimited,
	"unavailable":  ports.ErrWebSearchUnavailable,
}

// webSearchWorld is the state of a web search scenario.
type webSearchWorld struct {
	vault     *mutableSecrets
	transport *webSearchTransport
	search    ports.WebSearch // only the port: the scenarios are provider-independent
	results   []ports.WebResult
	err       error
}

// webSearch is the current scenario's world, reset before each one.
var webSearch *webSearchWorld

func initWebSearch(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		webSearch = &webSearchWorld{
			vault:     &mutableSecrets{values: map[ports.SecretRef]string{}},
			transport: &webSearchTransport{},
		}
		return ctx, nil
	})

	// Provider and vault.
	step(sc, `^the Tavily search provider configured with the secret "([^"]+)"$`, func(ref string) error {
		a, err := tavily.New(webSearch.vault, tavily.Config{
			APIKey:     ports.SecretRef(ref),
			HTTPClient: &http.Client{Transport: webSearch.transport},
		})
		if err != nil {
			return fmt.Errorf("tavily adapter: %w", err)
		}
		webSearch.search = a
		return nil
	})
	step(sc, `^the vault holds the key "([^"]+)" for "([^"]+)"$`, func(key, ref string) {
		webSearch.vault.set(ports.SecretRef(ref), key)
	})
	step(sc, `^the key "([^"]+)" is then stored in the vault for "([^"]+)"$`, func(key, ref string) {
		webSearch.vault.set(ports.SecretRef(ref), key)
	})
	step(sc, `^the vault holds no key for "([^"]+)"$`, func(ref string) {
		webSearch.vault.remove(ports.SecretRef(ref))
	})
	step(sc, `^the provider replays the response "([^"]+)"$`, func(file string) {
		webSearch.transport.cassette = filepath.Join(tavilyTestdata, file)
	})
	step(sc, `^a first search failed because the secret was not found$`, func(ctx context.Context) error {
		webSearch.run(ctx, "hexagonal architecture", 0)
		return webSearch.expectSecretNotFound()
	})

	// Actions.
	step(sc, `^Kleia searches the web for "([^"]*)"$`, func(ctx context.Context, text string) {
		webSearch.run(ctx, text, 0)
	})
	step(sc, `^Kleia searches the web for "([^"]*)" with at most (-?\d+) results$`,
		func(ctx context.Context, text string, n int) {
			webSearch.run(ctx, text, n)
		})

	// Outcomes.
	step(sc, `^the search returns the results$`, func(table *godog.Table) error {
		return webSearch.expectResults(table)
	})
	step(sc, `^the search returns (\d+) results$`, func(n int) error {
		if webSearch.err != nil {
			return fmt.Errorf("search failed: %w", webSearch.err)
		}
		if len(webSearch.results) != n {
			return fmt.Errorf("%d results, want %d: %+v", len(webSearch.results), n, webSearch.results)
		}
		return nil
	})
	step(sc, `^the search fails$`, func() error {
		if webSearch.err == nil {
			return fmt.Errorf("search succeeded with %+v, want a failure", webSearch.results)
		}
		return nil
	})
	step(sc, `^the search fails because the secret is not found$`, func() error {
		return webSearch.expectSecretNotFound()
	})
	step(sc, `^the search fails as "([^"]+)"$`, func(word string) error {
		want, err := lookup(webSearchFailures, "failure", word)
		if err != nil {
			return err
		}
		if !errors.Is(webSearch.err, want) {
			return fmt.Errorf("search error %w, want %w", webSearch.err, want)
		}
		return nil
	})
	step(sc, `^no request reached the provider$`, func() error {
		if reqs := webSearch.transport.received(); len(reqs) != 0 {
			return fmt.Errorf("%d requests reached the provider, want none", len(reqs))
		}
		return nil
	})
	step(sc, `^the provider received exactly (\d+) requests?$`, func(n int) error {
		if reqs := webSearch.transport.received(); len(reqs) != n {
			return fmt.Errorf("%d requests reached the provider, want %d", len(reqs), n)
		}
		return nil
	})
	step(sc, `^the provider received the query "([^"]*)" for (\d+) results$`, func(text string, n int) error {
		return webSearch.expectQuery(text, n)
	})
	step(sc, `^the provider received the key "([^"]+)" as a bearer token, never in the request body$`,
		func(key string) error {
			return webSearch.expectKey(key)
		})
}

func (w *webSearchWorld) run(ctx context.Context, text string, maxResults int) {
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	w.results, w.err = w.search.Search(ctx, ports.WebQuery{Text: text, MaxResults: maxResults})
}

func (w *webSearchWorld) expectSecretNotFound() error {
	if !errors.Is(w.err, ports.ErrSecretNotFound) {
		return fmt.Errorf("search error %w, want a secret not found", w.err)
	}
	return nil
}

func (w *webSearchWorld) expectResults(table *godog.Table) error {
	if w.err != nil {
		return fmt.Errorf("search failed: %w", w.err)
	}
	var want []ports.WebResult
	for _, row := range table.Rows[1:] {
		want = append(want, ports.WebResult{
			Title: row.Cells[0].Value, URL: row.Cells[1].Value, Snippet: row.Cells[2].Value,
		})
	}
	if len(w.results) != len(want) {
		return fmt.Errorf("results %+v, want %+v", w.results, want)
	}
	for i := range want {
		if w.results[i] != want[i] {
			return fmt.Errorf("result %d is %+v, want %+v", i+1, w.results[i], want[i])
		}
	}
	return nil
}

func (w *webSearchWorld) lastRequest() (searchRequest, error) {
	reqs := w.transport.received()
	if len(reqs) == 0 {
		return searchRequest{}, errors.New("no request reached the provider")
	}
	return reqs[len(reqs)-1], nil
}

func (w *webSearchWorld) expectQuery(text string, n int) error {
	r, err := w.lastRequest()
	if err != nil {
		return err
	}
	if r.method != http.MethodPost || !strings.HasSuffix(r.path, "/search") {
		return fmt.Errorf("request %s %s, want POST …/search", r.method, r.path)
	}
	var body struct {
		Query      string `json:"query"`
		MaxResults *int   `json:"max_results"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		return fmt.Errorf("unreadable request body %s: %w", r.body, err)
	}
	if body.Query != text || body.MaxResults == nil || *body.MaxResults != n {
		return fmt.Errorf("request body %s, want query %q and max_results %d", r.body, text, n)
	}
	return nil
}

func (w *webSearchWorld) expectKey(key string) error {
	r, err := w.lastRequest()
	if err != nil {
		return err
	}
	if got := r.header.Get("Authorization"); got != "Bearer "+key {
		return fmt.Errorf("authorization header %q, want the key as a bearer token", got)
	}
	if bytes.Contains(r.body, []byte(key)) {
		return fmt.Errorf("the key appears in the request body %s", r.body)
	}
	return nil
}

// mutableSecrets is an in-memory vault whose keys can change after the
// adapter is built. A missing key wraps ports.ErrSecretNotFound, like the
// keyring adapter.
type mutableSecrets struct {
	mu     sync.Mutex
	values map[ports.SecretRef]string
}

func (s *mutableSecrets) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[ref]
	if !ok {
		return "", fmt.Errorf("vault: %s: %w", ref, ports.ErrSecretNotFound)
	}
	return v, nil
}

func (s *mutableSecrets) set(ref ports.SecretRef, v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[ref] = v
}

func (s *mutableSecrets) remove(ref ports.SecretRef) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, ref)
}

// searchRequest is a request received by the fake provider.
type searchRequest struct {
	method string
	host   string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

// webSearchTransport replays a Tavily cassette, without network, and keeps
// every request it received.
type webSearchTransport struct {
	cassette string
	mu       sync.Mutex
	requests []searchRequest
}

func (t *webSearchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var raw []byte
	if req.Body != nil {
		var err error
		if raw, err = io.ReadAll(req.Body); err != nil {
			return nil, fmt.Errorf("reading the request: %w", err)
		}
		_ = req.Body.Close()
		req.Body = io.NopCloser(bytes.NewReader(raw))
	}
	t.mu.Lock()
	t.requests = append(t.requests, searchRequest{
		method: req.Method, host: req.URL.Host, path: req.URL.Path, query: req.URL.Query(), header: req.Header.Clone(), body: raw,
	})
	t.mu.Unlock()
	if t.cassette == "" {
		return nil, errors.New("no response planned by the scenario")
	}
	// While recording, the cassette would call the real provider.
	if cassette.Recording() {
		return nil, fmt.Errorf("%s=1: the scenarios replay cassettes, without network", cassette.RecordEnv)
	}
	resp, err := (&cassette.Transport{Path: t.cassette}).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("replay: %w", err)
	}
	return resp, nil
}

func (t *webSearchTransport) received() []searchRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]searchRequest(nil), t.requests...)
}
