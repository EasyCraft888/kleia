package ports

import (
	"context"
	"errors"
)

// WebSearch is the web search port (E9): a query gives back neutral
// results, whatever the provider behind it.
type WebSearch interface {
	Search(ctx context.Context, q WebQuery) ([]WebResult, error)
}

// WebQuery is a web search query. MaxResults <= 0 asks for
// WebSearchDefaultResults; above WebSearchMaxResults it is capped.
type WebQuery struct {
	Text       string
	MaxResults int
}

// WebResult is a provider-independent search result.
type WebResult struct {
	Title   string
	URL     string
	Snippet string
}

// Bounds of the number of results of a web search.
const (
	WebSearchDefaultResults = 5
	WebSearchMaxResults     = 10
)

// Failures of a web search. Adapters wrap them; callers test them with
// errors.Is, never an adapter's own error.
var (
	// ErrWebSearchUnauthorized: the provider refused the key (401, 403).
	ErrWebSearchUnauthorized = errors.New("web search: unauthorized")
	// ErrWebSearchRateLimited: the provider's rate limit is reached (429).
	ErrWebSearchRateLimited = errors.New("web search: rate limited")
	// ErrWebSearchNotConfigured: the provider lacks a setting it needs to be
	// reached (a missing or invalid address); nothing was sent.
	ErrWebSearchNotConfigured = errors.New("web search: not configured")
	// ErrWebSearchUnavailable: the provider cannot answer (any other non-2xx
	// status, network failure or unreadable response).
	ErrWebSearchUnavailable = errors.New("web search: unavailable")
)
