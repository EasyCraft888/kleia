// Package brave implements the ports.WebSearch port with the Brave Search
// API (https://api-dashboard.search.brave.com), which searches Brave's own
// index.
//
// The API key is read from the vault on every search, never kept by the
// adapter, and sent in the X-Subscription-Token header, never in the URL.
// Brave highlights the query words with <strong> tags: titles and snippets
// come back as plain text. Brave's errors become the port sentinels; there
// is no retry.
package brave

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// DefaultBaseURL is Brave's public API.
const DefaultBaseURL = "https://api.search.brave.com"

// maxResponseBytes bounds the response read from Brave: a larger body is
// unreadable, so a hostile or broken server cannot exhaust memory.
const maxResponseBytes = 1 << 20

// tokenInvalid is the code of Brave's 422 answer to a wrong key.
const tokenInvalid = "SUBSCRIPTION_TOKEN_INVALID"

// Config sets the adapter up.
type Config struct {
	APIKey     ports.SecretRef // reference of the key in the vault
	BaseURL    string          // empty: DefaultBaseURL
	HTTPClient *http.Client    // optional (tests, proxy); nil: http.DefaultClient
}

// Adapter is the Brave Search adapter.
type Adapter struct {
	secrets ports.Secrets
	cfg     Config
}

// New creates the adapter. The key is read from the vault on every search,
// never stored.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if secrets == nil {
		return nil, errors.New("brave: no vault")
	}
	if !cfg.APIKey.Valid() {
		return nil, fmt.Errorf("brave: invalid key reference %q", cfg.APIKey)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/")
	return &Adapter{secrets: secrets, cfg: cfg}, nil
}

// searchResponse is the part of Brave's response the adapter reads.
type searchResponse struct {
	Web struct {
		Results []struct {
			Title       string `json:"title"`
			URL         string `json:"url"`
			Description string `json:"description"`
		} `json:"results"`
	} `json:"web"`
}

// errorResponse is Brave's error body.
type errorResponse struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// Search implements ports.WebSearch.
func (a *Adapter) Search(ctx context.Context, q ports.WebQuery) ([]ports.WebResult, error) {
	if strings.TrimSpace(q.Text) == "" {
		return nil, errors.New("brave: empty query")
	}
	key, err := a.key(ctx)
	if err != nil {
		return nil, err
	}
	n := maxResults(q.MaxResults)
	endpoint := a.cfg.BaseURL + "/res/v1/web/search?" +
		url.Values{"q": {q.Text}, "count": {strconv.Itoa(n)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("brave: request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", key)
	resp, err := a.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("brave: %w: %w", ports.ErrWebSearchUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := read(resp.Body)
	if err != nil {
		return nil, err
	}
	if err := statusError(resp.StatusCode, raw); err != nil {
		return nil, err
	}
	results, err := decode(raw)
	if err != nil {
		return nil, err
	}
	if len(results) > n {
		results = results[:n]
	}
	return results, nil
}

// key reads the API key from the vault. A missing or empty key wraps
// ports.ErrSecretNotFound.
func (a *Adapter) key(ctx context.Context) (string, error) {
	key, err := a.secrets.Get(ctx, a.cfg.APIKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound):
		return "", fmt.Errorf("brave: api key: %w", ports.ErrSecretNotFound)
	case err != nil:
		return "", fmt.Errorf("brave: api key: %w", err)
	case key == "":
		return "", fmt.Errorf("brave: api key: %w", ports.ErrSecretNotFound)
	}
	return key, nil
}

// maxResults keeps the number of results between 1 and
// ports.WebSearchMaxResults.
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

// read reads a response body of at most maxResponseBytes.
func read(r io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("brave: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	if len(raw) > maxResponseBytes {
		return nil, fmt.Errorf("brave: %w: response over %d bytes", ports.ErrWebSearchUnavailable, maxResponseBytes)
	}
	return raw, nil
}

// statusError maps an HTTP status to a port sentinel; nil for a success.
// Brave answers a wrong key with 422 and the code tokenInvalid; any other
// 422 is a request Brave could not use.
func statusError(code int, body []byte) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Errorf("brave: %w (HTTP %d)", ports.ErrWebSearchUnauthorized, code)
	case code == http.StatusUnprocessableEntity && errorCode(body) == tokenInvalid:
		return fmt.Errorf("brave: %w (HTTP %d)", ports.ErrWebSearchUnauthorized, code)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("brave: %w (HTTP %d)", ports.ErrWebSearchRateLimited, code)
	default:
		return fmt.Errorf("brave: %w (HTTP %d)", ports.ErrWebSearchUnavailable, code)
	}
}

func errorCode(body []byte) string {
	var e errorResponse
	_ = json.Unmarshal(body, &e)
	return e.Error.Code
}

// decode turns Brave's response into neutral results, in plain text.
func decode(raw []byte) ([]ports.WebResult, error) {
	var body searchResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("brave: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	results := make([]ports.WebResult, 0, len(body.Web.Results))
	for _, res := range body.Web.Results {
		results = append(results, ports.WebResult{Title: plain(res.Title), URL: res.URL, Snippet: plain(res.Description)})
	}
	return results, nil
}

// tags are the HTML tags Brave puts in titles and snippets.
var tags = regexp.MustCompile(`<[^>]*>`)

// plain removes the tags of s, then decodes its entities: an encoded tag
// stays text.
func plain(s string) string {
	return html.UnescapeString(tags.ReplaceAllString(s, ""))
}
