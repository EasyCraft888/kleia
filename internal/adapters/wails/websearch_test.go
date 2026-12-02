package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// toolRuns is a ports.ToolRunHistory double: it records what it is asked
// and answers with fixed runs, or fails.
type toolRuns struct {
	runs  []ports.ToolRun
	err   error
	tool  string
	limit int
}

func (history *toolRuns) ToolRuns(_ context.Context, tool string, limit int) ([]ports.ToolRun, error) {
	history.tool, history.limit = tool, limit
	return history.runs, history.err
}

func TestWebSearchHistory(t *testing.T) {
	date := time.Date(2026, 11, 21, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	runs := &toolRuns{runs: []ports.ToolRun{
		{ConversationID: "trip", ConversationTitle: "Trip to Lyon", CallID: "call-2",
			Args: json.RawMessage(`{"query":"hotels lyon","max_results":3}`), Data: json.RawMessage(`{"results":[]}`), At: date},
		{ConversationID: "trip", CallID: "call-1", Args: json.RawMessage(`{"query":"  "}`), Data: json.RawMessage(`{}`), At: date},
		{ConversationID: "trip", CallID: "call-0", Args: json.RawMessage(`not json`), Data: json.RawMessage(`{}`), At: date},
		{ConversationID: "trip", CallID: "call-9", Args: json.RawMessage(`{"query":42}`), Data: json.RawMessage(`{}`), At: date},
		{ConversationID: "old", ConversationTitle: "", CallID: "call-1",
			Args: json.RawMessage(`{"query":"old search"}`), Data: json.RawMessage(`{"results":[{"title":"a"}]}`)},
	}}
	enabled := false
	service := wails.NewWebSearchService(runs, func() bool { return enabled })
	got, err := service.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if runs.tool != "websearch.search" || runs.limit != 50 {
		t.Errorf("asked for %q, limit %d; want websearch.search, 50", runs.tool, runs.limit)
	}
	want := wails.WebSearchHistory{Enabled: false, Entries: []wails.WebSearchEntry{
		{ConversationID: "trip", ConversationTitle: "Trip to Lyon", CallID: "call-2", Query: "hotels lyon",
			At: "2026-11-21T09:00:00Z", Data: json.RawMessage(`{"results":[]}`)},
		{ConversationID: "old", CallID: "call-1", Query: "old search", Data: json.RawMessage(`{"results":[{"title":"a"}]}`)},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v\nwant %+v", got, want)
	}
	raw, err := json.Marshal(got.Entries[1])
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"conversationId":"old","conversationTitle":"","callId":"call-1","query":"old search","data":{"results":[{"title":"a"}]}}`; string(raw) != want {
		t.Errorf("an entry without a time = %s, want %s", raw, want)
	}
	enabled = true
	if got, err := service.History(context.Background()); err != nil || !got.Enabled {
		t.Errorf("module on: %+v, %v", got, err)
	}
}

func TestWebSearchHistoryEmpty(t *testing.T) {
	got, err := wails.NewWebSearchService(&toolRuns{}, func() bool { return true }).History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil || string(raw) != `{"enabled":true,"entries":[]}` {
		t.Errorf("empty history = %s, %v; want an empty list, not null", raw, err)
	}
}

func TestWebSearchHistoryFailureIsACode(t *testing.T) {
	service := wails.NewWebSearchService(&toolRuns{err: errors.New("disk full")}, func() bool { return true })
	if _, err := service.History(context.Background()); wails.Classify(err).Code != errcode.Internal || err.Error() != "internal" {
		t.Errorf("history: %v", err)
	}
}
