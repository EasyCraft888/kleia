package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/modules/websearch"
	"github.com/easycraft/kleia/internal/ports"
)

// Web search history steps (E9-5): the "Web search" panel's history, as the
// interface receives it from the Wails WebSearchService. The conversations
// live in the real SQLite database, in the temporary folder of the E9-2
// world (searchModule), whose settings say whether the module is on: the
// service's enabled flag is the single resolution rule of the modules
// (module.Resolve on the current settings), as the composition root wires
// it.
//
// The saved conversations are written through the store's own Save, in the
// shape the agent persists a tool call (agent.runTools): an assistant
// message with the call, then a tool message with its result, whose view
// data is set on success only (agent.viewData, ADR 0011). A call's id is
// numbered from 1 in each conversation, as the providers number them: two
// conversations hold calls with the same id.
//
// The interface only sees JSON: the steps decode the history from the JSON
// of the service's answer.

// historyLimit is the size of the history the panel shows.
const historyLimit = 50

// historyResults are the results a search of this feature returns: a search
// with n results returns the first n.
var historyResults = []webResultView{
	{
		Title:   "Hexagonal architecture (software)",
		URL:     "https://en.wikipedia.org/wiki/Hexagonal_architecture_(software)",
		Snippet: "The hexagonal architecture, or ports and adapters architecture, is an architectural pattern used in software design.",
	},
	{
		Title:   "Ports & Adapters Architecture",
		URL:     "https://alistair.cockburn.us/hexagonal-architecture/",
		Snippet: "Allow an application to equally be driven by users, programs, automated test or batch scripts.",
	},
	{
		Title:   "Hexagonal Architecture in Go",
		URL:     "https://example.org/go-hexagonal",
		Snippet: "A practical guide to ports and adapters with Go interfaces.",
	},
}

// historyDelivery is what E9-5 delivers to the composition root: the web
// search history of the side panel.
type historyDelivery struct {
	history func(ctx context.Context) (any, error)
}

// deliverWebSearchHistory is the only place the steps reach E9-5's code.
// Once it exists, its body becomes, in substance:
//
//	svc := wails.NewWebSearchService(runs, enabled) // runs: ports.ToolRunHistory
//	return historyDelivery{
//		history: func(ctx context.Context) (any, error) { return svc.History(ctx) },
//	}, nil
func deliverWebSearchHistory(runs *sqlite.Store, enabled func() bool) (historyDelivery, error) {
	svc := wails.NewWebSearchService(runs, enabled)
	return historyDelivery{
		history: func(ctx context.Context) (any, error) { return svc.History(ctx) },
	}, nil
}

// historyEntryJSON is an entry of the history, as the frontend receives it:
// the JSON of wails.WebSearchEntry. At is absent when the time is unknown.
type historyEntryJSON struct {
	ConversationID    string          `json:"conversationId"`
	ConversationTitle string          `json:"conversationTitle"`
	CallID            string          `json:"callId"`
	Query             string          `json:"query"`
	At                *string         `json:"at"`
	Data              json.RawMessage `json:"data"`
}

// historyJSON is the history, as the frontend receives it: the JSON of
// wails.WebSearchHistory.
type historyJSON struct {
	Enabled *bool              `json:"enabled"`
	Entries []historyEntryJSON `json:"entries"`
}

// savedCall is a tool call of a saved conversation, and its outcome.
type savedCall struct {
	tool    string
	query   string
	at      time.Time // zero: saved before message times were kept
	status  command.Status
	results int // on success, the first results of historyResults
}

// historyWorld is the state of a web search history scenario.
type historyWorld struct {
	store  *sqlite.Store
	opened *historyJSON
	expect map[string]int // query → results its search returned
}

var searchHistory *historyWorld

func initWebSearchHistory(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		searchHistory = &historyWorld{expect: map[string]int{}}
		return ctx, nil
	})
	// The hook reports only its own failure: returning the step's error
	// would have godog repeat it in the report.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if searchHistory.store != nil {
			_ = searchHistory.store.Close()
		}
		return ctx, nil
	})

	// Scenery: the saved conversations.
	step(sc, `^the conversation "([^"]+)" titled "([^"]+)" holds these web searches:$`,
		func(ctx context.Context, id, title string, table *godog.Table) error {
			calls, err := webSearchRows(table)
			if err != nil {
				return err
			}
			return searchHistory.save(ctx, id, title, calls)
		})
	step(sc, `^the conversation "([^"]+)" titled "([^"]+)" holds these tool calls:$`,
		func(ctx context.Context, id, title string, table *godog.Table) error {
			calls, err := toolCallRows(table)
			if err != nil {
				return err
			}
			return searchHistory.save(ctx, id, title, calls)
		})
	step(sc, `^the conversation "([^"]+)" titled "([^"]+)" holds (\d+) web searches, the n-th for "topic n" at n minutes past "([^"]+)"$`,
		func(ctx context.Context, id, title string, n int, from string) error {
			start, err := time.Parse(time.RFC3339, from)
			if err != nil {
				return fmt.Errorf("start %q: %w", from, err)
			}
			calls := make([]savedCall, 0, n)
			for i := 1; i <= n; i++ {
				calls = append(calls, savedCall{
					tool: webSearchToolName, query: fmt.Sprintf("topic %d", i),
					at: start.Add(time.Duration(i) * time.Minute), status: command.StatusSuccess, results: 1,
				})
			}
			return searchHistory.save(ctx, id, title, calls)
		})

	// Action.
	step(sc, `^the user opens the web search history$`, func(ctx context.Context) error {
		return searchHistory.open(ctx)
	})

	// Outcomes.
	step(sc, `^the history lists exactly, in order:$`, func(table *godog.Table) error {
		return searchHistory.expectEntries(table)
	})
	step(sc, `^each entry carries the results the chat shows for its search$`, func() error {
		h, err := searchHistory.history()
		if err != nil {
			return err
		}
		for _, e := range h.Entries {
			n, ok := searchHistory.expect[e.Query]
			if !ok {
				return fmt.Errorf("the history lists %q, which no scenario step searched", e.Query)
			}
			var got struct {
				Results []webResultView `json:"results"`
			}
			if err := json.Unmarshal(e.Data, &got); err != nil {
				return fmt.Errorf("the entry %q: data %s is not a list of results (%w)", e.Query, e.Data, err)
			}
			if !slices.Equal(got.Results, historyResults[:n]) {
				return fmt.Errorf("the entry %q carries the results %+v, want %+v", e.Query, got.Results, historyResults[:n])
			}
		}
		return nil
	})
	step(sc, `^the history says the web search module is (on|off)$`, func(state string) error {
		h, err := searchHistory.history()
		if err != nil {
			return err
		}
		if h.Enabled == nil {
			return errors.New(`the history carries no "enabled" flag`)
		}
		if *h.Enabled != (state == "on") {
			return fmt.Errorf("the history says enabled = %v, want the module %s", *h.Enabled, state)
		}
		return nil
	})
	step(sc, `^the history lists (\d+) searches, from "([^"]+)" down to "([^"]+)"$`, func(n int, first, last string) error {
		h, err := searchHistory.history()
		if err != nil {
			return err
		}
		if n != historyLimit {
			return fmt.Errorf("the feature expects %d searches, the panel's limit is %d", n, historyLimit)
		}
		if len(h.Entries) != n {
			return fmt.Errorf("the history lists %d searches, want %d", len(h.Entries), n)
		}
		from, to := topicNumber(first), topicNumber(last)
		for i, e := range h.Entries {
			if want := fmt.Sprintf("topic %d", from-i); e.Query != want {
				return fmt.Errorf("entry %d is %q, want %q (from %q down to %q)", i+1, e.Query, want, first, last)
			}
		}
		if from-n+1 != to {
			return fmt.Errorf("from %q, %d searches end at topic %d, not %q", first, n, from-n+1, last)
		}
		return nil
	})
}

var topicPattern = regexp.MustCompile(`^topic (\d+)$`)

func topicNumber(query string) int {
	m := topicPattern.FindStringSubmatch(query)
	if m == nil {
		return -1
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// webSearchRows reads a table of successful web searches: query, results
// at (empty: unknown), results.
func webSearchRows(table *godog.Table) ([]savedCall, error) {
	var calls []savedCall
	for _, row := range table.Rows[1:] {
		at, err := cellTime(row.Cells[1].Value)
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(row.Cells[2].Value)
		if err != nil || n < 0 || n > len(historyResults) {
			return nil, fmt.Errorf("results %q: from 0 to %d", row.Cells[2].Value, len(historyResults))
		}
		calls = append(calls, savedCall{
			tool: webSearchToolName, query: row.Cells[0].Value, at: at, status: command.StatusSuccess, results: n,
		})
	}
	return calls, nil
}

var resultsOutcome = regexp.MustCompile(`^(\d+) results?$`)

// toolCallRows reads a table of tool calls: tool, query, at, outcome
// ("<n> results", "no results", "failed", "refused by the user").
func toolCallRows(table *godog.Table) ([]savedCall, error) {
	var calls []savedCall
	for _, row := range table.Rows[1:] {
		at, err := cellTime(row.Cells[2].Value)
		if err != nil {
			return nil, err
		}
		c := savedCall{tool: row.Cells[0].Value, query: row.Cells[1].Value, at: at}
		switch outcome := row.Cells[3].Value; {
		case outcome == "no results":
			c.status = command.StatusSuccess
		case outcome == "failed":
			c.status = command.StatusFailed
		case outcome == "refused by the user":
			c.status = command.StatusRejected
		case resultsOutcome.MatchString(outcome):
			c.status = command.StatusSuccess
			c.results, _ = strconv.Atoi(resultsOutcome.FindStringSubmatch(outcome)[1])
			if c.results > len(historyResults) {
				return nil, fmt.Errorf("outcome %q: at most %d results", outcome, len(historyResults))
			}
		default:
			return nil, fmt.Errorf("unknown outcome %q", outcome)
		}
		calls = append(calls, c)
	}
	return calls, nil
}

func cellTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("time %q: %w", value, err)
	}
	return at, nil
}

// db opens the database of the scenario, in the E9-2 world's folder.
func (h *historyWorld) db(ctx context.Context) (*sqlite.Store, error) {
	if h.store != nil {
		return h.store, nil
	}
	w, err := moduleWorld()
	if err != nil {
		return nil, err
	}
	s, err := openStore(ctx, filepath.Join(w.dir, "kleia.db"))
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	h.store = s
	return s, nil
}

// save writes the conversation with these calls, in order, as the agent
// persists them.
func (h *historyWorld) save(ctx context.Context, id, title string, calls []savedCall) error {
	store, err := h.db(ctx)
	if err != nil {
		return err
	}
	conv := ports.Conversation{ID: ports.ConversationID(id), Title: title}
	for i, c := range calls {
		callID := fmt.Sprintf("call-%d", i+1)
		args := `{"query":` + quote(c.query) + `}`
		result := ports.ToolResultPart{CallID: callID, IsError: c.status != command.StatusSuccess}
		if c.status == command.StatusSuccess {
			data, err := json.Marshal(struct {
				Results []webResultView `json:"results"`
			}{Results: historyResults[:c.results]})
			if err != nil {
				return fmt.Errorf("view data: %w", err)
			}
			result.Content, result.Data = "search results", data
			// Web results are external content (E9-2).
			result.Untrusted = c.tool == webSearchToolName
			if c.tool == webSearchToolName {
				h.expect[c.query] = c.results
			}
		} else {
			result.Content = string(c.status) + " : " + c.query
		}
		// conversation.Append dates a message without time with "now": the
		// messages saved before message times are appended by hand.
		messages := []ports.Message{
			conversation.UserMessage("Search the web for " + c.query),
			{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{
				ports.ToolCallPart{ID: callID, Name: c.tool, Args: json.RawMessage(args)},
			}},
			conversation.ToolMessage([]ports.ToolResultPart{result}),
		}
		for _, m := range messages {
			m.At = c.at
			conv.Messages = append(conv.Messages, m)
		}
		if conv.CreatedAt.IsZero() || (!c.at.IsZero() && c.at.Before(conv.CreatedAt)) {
			conv.CreatedAt = c.at
		}
		if c.at.After(conv.UpdatedAt) {
			conv.UpdatedAt = c.at
		}
	}
	if err := store.Save(ctx, conv); err != nil {
		return fmt.Errorf("saving the conversation %s: %w", id, err)
	}
	return nil
}

// open has the side panel read the history, as the interface does.
func (h *historyWorld) open(ctx context.Context) error {
	store, err := h.db(ctx)
	if err != nil {
		return err
	}
	settings := searchModule.store
	enabled := func() bool {
		return module.Resolve([]module.Module{manifestModule{websearch.Manifest()}}, settings.Current())[0].Enabled
	}
	d, err := deliverWebSearchHistory(store, enabled)
	if err != nil {
		return err
	}
	out, err := d.history(ctx)
	if err != nil {
		return fmt.Errorf("the web search history failed: %w", err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return fmt.Errorf("encoding the history: %w", err)
	}
	var got historyJSON
	if err := json.Unmarshal(raw, &got); err != nil {
		return fmt.Errorf("decoding the history %s: %w", raw, err)
	}
	h.opened = &got
	return nil
}

func (h *historyWorld) history() (*historyJSON, error) {
	if h.opened == nil {
		return nil, errors.New("the user did not open the web search history")
	}
	return h.opened, nil
}

// expectEntries checks the history lists exactly the rows of the table, in
// order: conversation id, conversation title, query, at (empty: absent),
// number of results. Every entry has a call id.
func (h *historyWorld) expectEntries(table *godog.Table) error {
	got, err := h.history()
	if err != nil {
		return err
	}
	var want, shown []string
	for _, row := range table.Rows[1:] {
		at := row.Cells[3].Value
		if at != "" {
			t, err := time.Parse(time.RFC3339, at)
			if err != nil {
				return fmt.Errorf("at %q: %w", at, err)
			}
			at = t.UTC().Format(time.RFC3339)
		}
		want = append(want, strings.Join([]string{
			row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value, "at " + at, row.Cells[4].Value + " results",
		}, " | "))
	}
	for _, e := range got.Entries {
		if e.CallID == "" {
			return fmt.Errorf("the entry %q has no call id", e.Query)
		}
		at := ""
		if e.At != nil {
			if *e.At == "" {
				return fmt.Errorf(`the entry %q has an empty "at": an unknown time is omitted`, e.Query)
			}
			t, err := time.Parse(time.RFC3339, *e.At)
			if err != nil {
				return fmt.Errorf("the entry %q: at %q is not RFC 3339: %w", e.Query, *e.At, err)
			}
			at = t.UTC().Format(time.RFC3339)
		}
		var data struct {
			Results []json.RawMessage `json:"results"`
		}
		if err := json.Unmarshal(e.Data, &data); err != nil || data.Results == nil {
			return fmt.Errorf("the entry %q: data %s is not a list of results (%w)", e.Query, e.Data, err)
		}
		shown = append(shown, strings.Join([]string{
			e.ConversationID, e.ConversationTitle, e.Query, "at " + at, strconv.Itoa(len(data.Results)) + " results",
		}, " | "))
	}
	if strings.Join(shown, "\n") != strings.Join(want, "\n") {
		return fmt.Errorf("the history lists:\n%s\nwant:\n%s", strings.Join(shown, "\n"), strings.Join(want, "\n"))
	}
	return nil
}
