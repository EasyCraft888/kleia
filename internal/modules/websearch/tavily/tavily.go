// Package tavily implements the ports.WebSearch port with Tavily's search
// API (https://docs.tavily.com).
//
// The API key is read from the vault on every search, never kept by the
// adapter, and sent as a bearer token, never in the request body. Tavily's
// errors become the port sentinels; there is no retry.
package tavily

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// DefaultBaseURL is Tavily's public API.
const DefaultBaseURL = "https://api.tavily.com"

// maxResponseBytes bounds the response read from Tavily: a larger body is
// unreadable, so a hostile or broken server cannot exhaust memory.
const maxResponseBytes = 1 << 20

// Config sets the adapter up.
type Config struct {
	APIKey     ports.SecretRef // reference of the key in the vault
	BaseURL    string          // empty: DefaultBaseURL
	HTTPClient *http.Client    // optional (tests, proxy); nil: http.DefaultClient
}

// Adapter is the Tavily adapter.
type Adapter struct {
	secrets ports.Secrets
	cfg     Config
}

// New creates the adapter. The key is read from the vault on every search,
// never stored.
func New(secrets ports.Secrets, cfg Config) (*Adapter, error) {
	if secrets == nil {
		return nil, errors.New("tavily: no vault")
	}
	if !cfg.APIKey.Valid() {
		return nil, fmt.Errorf("tavily: invalid key reference %q", cfg.APIKey)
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

// searchRequest is the body sent to Tavily: nothing beyond the query and the
// number of results.
type searchRequest struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
}

// searchResponse is the part of Tavily's response the adapter reads.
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
		return nil, errors.New("tavily: empty query")
	}
	key, err := a.key(ctx)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(searchRequest{Query: q.Text, MaxResults: maxResults(q.MaxResults)})
	if err != nil {
		return nil, fmt.Errorf("tavily: request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+"/search", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("tavily: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := a.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tavily: %w: %w", ports.ErrWebSearchUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp.StatusCode); err != nil {
		return nil, err
	}
	return decode(resp.Body)
}

// key reads the API key from the vault. A missing or empty key wraps
// ports.ErrSecretNotFound.
func (a *Adapter) key(ctx context.Context) (string, error) {
	key, err := a.secrets.Get(ctx, a.cfg.APIKey)
	switch {
	case errors.Is(err, ports.ErrSecretNotFound):
		return "", fmt.Errorf("tavily: api key: %w", ports.ErrSecretNotFound)
	case err != nil:
		return "", fmt.Errorf("tavily: api key: %w", err)
	case key == "":
		return "", fmt.Errorf("tavily: api key: %w", ports.ErrSecretNotFound)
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

// statusError maps an HTTP status to a port sentinel; nil for a success.
func statusError(code int) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return fmt.Errorf("tavily: %w (HTTP %d)", ports.ErrWebSearchUnauthorized, code)
	case code == http.StatusTooManyRequests:
		return fmt.Errorf("tavily: %w (HTTP %d)", ports.ErrWebSearchRateLimited, code)
	default:
		return fmt.Errorf("tavily: %w (HTTP %d)", ports.ErrWebSearchUnavailable, code)
	}
}

// decode turns Tavily's response into neutral results. A body over
// maxResponseBytes is unreadable.
func decode(r io.Reader) ([]ports.WebResult, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("tavily: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	if len(raw) > maxResponseBytes {
		return nil, fmt.Errorf("tavily: %w: response over %d bytes", ports.ErrWebSearchUnavailable, maxResponseBytes)
	}
	var body searchResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("tavily: %w: response: %w", ports.ErrWebSearchUnavailable, err)
	}
	results := make([]ports.WebResult, 0, len(body.Results))
	for _, res := range body.Results {
		results = append(results, ports.WebResult{Title: res.Title, URL: res.URL, Snippet: res.Content})
	}
	return results, nil
}
