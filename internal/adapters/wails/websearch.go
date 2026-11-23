package wails

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/ports"
)

// webSearchHistoryLimit is the number of searches the panel lists.
const webSearchHistoryLimit = 50

// WebSearchEntry is a past web search of the "Web search" side panel.
type WebSearchEntry struct {
	ConversationID    string `json:"conversationId"`
	ConversationTitle string `json:"conversationTitle"`
	CallID            string `json:"callId"`
	Query             string `json:"query"`
	// At is when the results came back: an RFC 3339 date, formatted by the
	// frontend; omitted when unknown (saved before message times were kept).
	At string `json:"at,omitempty"`
	// Data is the view data of the results, as the chat receives it: the
	// view validates it (ADR 0011).
	Data json.RawMessage `json:"data"`
}

// WebSearchHistory is the content of the "Web search" side panel.
type WebSearchHistory struct {
	// Enabled says whether the web search module is on.
	Enabled bool             `json:"enabled"`
	Entries []WebSearchEntry `json:"entries"`
}

// WebSearchService exposes the web search history to the frontend (E9-5).
// Reading it is a user action, not a tool call: it reads the saved
// conversations directly, is not journaled, and works while the module is
// off.
type WebSearchService struct {
	gated
	runs    ports.ToolRunHistory
	enabled func() bool
}

// NewWebSearchService creates the service. enabled tells whether the web
// search module is on, by the modules' resolution rule.
func NewWebSearchService(runs ports.ToolRunHistory, enabled func() bool) *WebSearchService {
	return &WebSearchService{runs: runs, enabled: enabled}
}

// History returns the most recent successful web searches across the
// conversations, the newest first.
func (s *WebSearchService) History(ctx context.Context) (WebSearchHistory, error) {
	if err := s.closed(); err != nil {
		return WebSearchHistory{}, err
	}
	runs, err := s.runs.ToolRuns(ctx, websearch.Name, webSearchHistoryLimit)
	if err != nil {
		return WebSearchHistory{}, fail(err)
	}
	entries := make([]WebSearchEntry, 0, len(runs))
	for _, r := range runs {
		query, ok := webSearchQuery(r.Args)
		if !ok {
			continue
		}
		e := WebSearchEntry{
			ConversationID:    string(r.ConversationID),
			ConversationTitle: r.ConversationTitle,
			CallID:            r.CallID,
			Query:             query,
			Data:              r.Data,
		}
		if !r.At.IsZero() {
			e.At = r.At.UTC().Format(time.RFC3339)
		}
		entries = append(entries, e)
	}
	return WebSearchHistory{Enabled: s.enabled(), Entries: entries}, nil
}

// webSearchQuery is the query of a websearch.search call; false when the
// arguments hold no query.
func webSearchQuery(args json.RawMessage) (string, bool) {
	var in struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.Query) == "" {
		return "", false
	}
	return in.Query, true
}
