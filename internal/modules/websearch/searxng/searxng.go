// Package searxng implements the ports.WebSearch port with SearXNG
// (https://docs.searxng.org), the open-source metasearch engine the user
// hosts. It needs no key: the adapter calls the instance's JSON API,
// GET <base>/search?q=…&format=json.
//
// The base URL is read on every search, so a change of the settings applies
// from the next one. SearXNG answers 403 when its JSON format is not enabled
// (search.formats in settings.yml): it becomes ports.ErrWebSearchUnauthorized,
// the instance refusing the request. There is no retry.
package searxng

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// maxResponseBytes bounds the response read from the instance: SearXNG
// sends every result it gathered, with their metadata, but a larger body is
// unreadable, so a hostile or broken server cannot exhaust memory.
const maxResponseBytes = 2 << 20

// Config sets the adapter up.
type Config struct {
	// BaseURL gives the instance's address on every search; "" means not
	// configured.
	BaseURL    func() string
	HTTPClient *http.Client // optional (tests, proxy); nil: http.DefaultClient
}

// Adapter is the SearXNG adapter.
type Adapter struct {
	cfg Config
}

// New creates the adapter.
func New(cfg Config) (*Adapter, error) {
	if cfg.BaseURL == nil {
		return nil, errors.New("searxng: no base URL source")
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	return &Adapter{cfg: cfg}, nil
}

// searchResponse is the part of SearXNG's response the adapter reads.
type searchResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

// Search implements ports.WebSearch.
func (a *Adapter) Search(ctx context.Context, q ports.WebQuery) ([]ports.WebResult, error) {
	if strings.TrimSpace(q.Text) == "" {
		return nil, errors.New("searxng: empty query")
	}
	endpoint, err := searchURL(a.cfg.BaseURL(), q.Text)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("searxng: request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("searxng: %w: %w", ports.ErrWebSearchUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, err
	}
	results, err := decode(resp.Body)
	if err != nil {
		return nil, err
	}
	if n := maxResults(q.MaxResults); len(results) > n {
		results = results[:n]
	}
	return results, nil
}

// searchURL is <base>/search with the query and the JSON format. The base
// must be an http(s) address with a host, else the search is not
// configured.
func searchURL(base, query string) (string, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", fmt.Errorf("searxng: no base URL: %w", ports.ErrWebSearchNotConfigured)
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("searxng: base URL is not an http(s) address: %w", ports.ErrWebSearchNotConfigured)
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/search"
	u.RawQuery = url.Values{"q": {query}, "format": {"json"}}.Encode()
	u.Fragment = ""
	return u.String(), nil
}

// maxResults keeps the number of results between 1 and
// ports.WebSearchMaxResults. SearXNG has no such parameter: the adapter
// keeps the first ones, in the instance's order.
func maxResults(n int) int {
	switch {
	case n <= 0:
		return ports.WebSearchDefaultResults
	case n > ports.WebSearchMaxResults:
		return ports.WebSearchMaxResults
	default:
		return n
	}
}

// statusError maps an HTTP status to a port sentinel; nil for a success.
func statusError(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Errorf("searxng: %w (HTTP %d)", ports.ErrWebSearchUnauthorized, code)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("searxng: %w (HTTP %d)", ports.ErrWebSearchRateLimited, code)
	default:
		return fmt.Errorf("searxng: %w (HTTP %d)", ports.ErrWebSearchUnavailable, code)
	}
}

// decode turns SearXNG's response into neutral results. A body over
// maxResponseBytes is unreadable.
func decode(r io.Reader) ([]ports.WebResult, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("searxng: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	if len(raw) > maxResponseBytes {
		return nil, fmt.Errorf("searxng: %w: response over %d bytes", ports.ErrWebSearchUnavailable, maxResponseBytes)
	}
	var body searchResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("searxng: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	results := make([]ports.WebResult, 0, len(body.Results))
	for _, res := range body.Results {
		results = append(results, ports.WebResult{Title: res.Title, URL: res.URL, Snippet: res.Content})
	}
	return results, nil
}
