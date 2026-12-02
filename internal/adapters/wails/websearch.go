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
func (service *WebSearchService) History(ctx context.Context) (WebSearchHistory, error) {
	runs, err := service.runs.ToolRuns(ctx, websearch.Name, webSearchHistoryLimit)
	if err != nil {
		return WebSearchHistory{}, fail(err)
	}
	entries := make([]WebSearchEntry, 0, len(runs))
	for _, run := range runs {
		query, ok := webSearchQuery(run.Args)
		if !ok {
			continue
		}
		entry := WebSearchEntry{
			ConversationID:    string(run.ConversationID),
			ConversationTitle: run.ConversationTitle,
			CallID:            run.CallID,
			Query:             query,
			Data:              run.Data,
		}
		if !run.At.IsZero() {
			entry.At = run.At.UTC().Format(time.RFC3339)
		}
		entries = append(entries, entry)
	}
	return WebSearchHistory{Enabled: service.enabled(), Entries: entries}, nil
}

// webSearchQuery is the query of a websearch.search call; false when the
// arguments hold no query.
func webSearchQuery(arguments json.RawMessage) (string, bool) {
	var parsed struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(arguments, &parsed); err != nil || strings.TrimSpace(parsed.Query) == "" {
		return "", false
	}
	return parsed.Query, true
}
