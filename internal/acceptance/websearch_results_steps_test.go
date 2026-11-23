package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

// Web search results steps (E9-3): the structured results of
// websearch.search, as the interface receives them. They extend the E9-2
// world (searchModule): same security core, registry, scripted model and
// replayed Tavily cassettes.
//
// The interface only sees JSON: the steps read the results from the JSON of
// the event of the finished call (wails.NewAgentEvent) and of the reopened
// conversation (wails.ChatService.Open), under the call's "data" key,
// exactly as the frontend decodes them. The reopened conversation comes
// from a real SQLite file in the scenario's temporary folder, written by the
// session manager and read back after the store is closed and reopened.

// resultsReference is the fixed date of the conversations of this feature.
var resultsReference = time.Date(2026, time.November, 21, 9, 0, 0, 0, time.UTC)

// resultsConversation is the conversation saved on disk.
const resultsConversation = ports.ConversationID("websearch-results")

// webResultView is a result as the interface decodes it from "data".
type webResultView struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// resultsWorld is the conversation on disk of a web search results scenario.
type resultsWorld struct {
	store    *sqlite.Store
	reopened wails.ChatState
}

var searchResults *resultsWorld

func initWebSearchResults(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		searchResults = &resultsWorld{}
		return ctx, nil
	})
	// The hook reports only its own failure: returning the step's error
	// would have godog repeat it in the report.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if searchResults.store != nil {
			_ = searchResults.store.Close()
		}
		return ctx, nil
	})

	// Scenery: an exchange saved in the conversations database.
	step(sc, `^the user asked Kleia "([^"]+)" in a conversation saved on disk$`, func(ctx context.Context, text string) error {
		return searchResults.askOnDisk(ctx, text)
	})

	// Action.
	step(sc, `^the user reopens the conversation after restarting Kleia$`, func(ctx context.Context) error {
		return searchResults.reopen(ctx)
	})

	// Outcomes.
	step(sc, `^the interface shows the finished search with these results, in order:$`, func(table *godog.Table) error {
		data, err := finishedSearchData()
		if err != nil {
			return err
		}
		return expectResultsData("the event of the finished search", data, table)
	})
	step(sc, `^the reopened conversation shows the search with these results, in order:$`, func(table *godog.Table) error {
		data, err := searchResults.reopenedSearchData()
		if err != nil {
			return err
		}
		return expectResultsData("the reopened conversation", data, table)
	})
	step(sc, `^nothing the model received mentions "([^"]+)" or "([^"]+)"$`, func(first, second string) error {
		reqs := searchModule.llm.Requests()
		if len(reqs) == 0 {
			return errors.New("the model was never called")
		}
		for i, req := range reqs {
			raw, err := json.Marshal(req.Messages)
			if err != nil {
				return fmt.Errorf("request %d: %w", i+1, err)
			}
			for _, word := range []string{first, second} {
				if strings.Contains(string(raw), word) {
					return fmt.Errorf("request %d to the model mentions %q:\n%s", i+1, word, raw)
				}
			}
		}
		return nil
	})
}

// askOnDisk runs the exchange as the application does: the session manager
// runs the agent on the module world's tools and saves the conversation in
// a SQLite file.
func (r *resultsWorld) askOnDisk(ctx context.Context, text string) error {
	w, err := moduleWorld()
	if err != nil {
		return err
	}
	if err := r.open(ctx, w); err != nil {
		return err
	}
	conv := ports.Conversation{ID: resultsConversation, CreatedAt: resultsReference, UpdatedAt: resultsReference}
	if err := r.store.Save(ctx, conv); err != nil {
		return fmt.Errorf("new conversation: %w", err)
	}
	m, err := r.sessions(w, func(id ports.ConversationID, e agent.Event) { w.record(id, e) })
	if err != nil {
		return err
	}
	done, err := m.Start(ctx, resultsConversation, text)
	if err != nil {
		return fmt.Errorf("the message %q was refused: %w", text, err)
	}
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("the message %q failed: %w", text, err)
		}
		return nil
	case <-time.After(agentToolTimeout):
		return fmt.Errorf("the message %q did not end", text)
	}
}

// reopen closes the database, opens it again and has the interface open the
// conversation, as after a restart of Kleia.
func (r *resultsWorld) reopen(ctx context.Context) error {
	w := searchModule
	if r.store == nil || w == nil {
		return errors.New("no conversation was saved on disk")
	}
	if err := r.store.Close(); err != nil {
		return fmt.Errorf("closing the database: %w", err)
	}
	r.store = nil
	if err := r.open(ctx, w); err != nil {
		return err
	}
	m, err := r.sessions(w, nil)
	if err != nil {
		return err
	}
	r.reopened, err = wails.NewChatService(m, r.store, nil, nil, nil).Open(ctx, string(resultsConversation))
	if err != nil {
		return fmt.Errorf("reopening the conversation: %w", err)
	}
	return nil
}

func (r *resultsWorld) open(ctx context.Context, w *searchModuleWorld) error {
	s, err := openStore(ctx, filepath.Join(w.dir, "kleia.db"))
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
	}
	r.store = s
	return nil
}

func (r *resultsWorld) sessions(w *searchModuleWorld, sink agent.Sink) (*session.Manager, error) {
	m, err := session.New(session.Deps{
		Store: r.store, Models: fixedModels{llm: w.llm}, Tools: w.tools, Sink: sink,
		Now: func() time.Time { return resultsReference },
	})
	if err != nil {
		return nil, fmt.Errorf("sessions: %w", err)
	}
	return m, nil
}

// finishedSearchData is the "data" of the last finished websearch.search
// call, as the JSON event the interface receives carries it.
func finishedSearchData() (json.RawMessage, error) {
	var found *wails.ToolCallEvent
	for _, e := range searchModule.recorded() {
		if e.Kind == "tool_call_finished" && e.ToolCall != nil && e.ToolCall.Name == webSearchToolName {
			found = e.ToolCall
		}
	}
	if found == nil {
		return nil, fmt.Errorf("the interface received no finished %s", webSearchToolName)
	}
	return dataOf(found)
}

// reopenedSearchData is the "data" of the last websearch.search call of the
// reopened conversation, as the JSON the interface receives carries it.
func (r *resultsWorld) reopenedSearchData() (json.RawMessage, error) {
	var found *wails.ChatToolCall
	for i := range r.reopened.Messages {
		for j := range r.reopened.Messages[i].ToolCalls {
			if c := &r.reopened.Messages[i].ToolCalls[j]; c.Name == webSearchToolName {
				found = c
			}
		}
	}
	if found == nil {
		return nil, fmt.Errorf("the reopened conversation shows no %s call: %+v", webSearchToolName, r.reopened.Messages)
	}
	return dataOf(found)
}

// dataOf encodes the tool call as the interface receives it and returns its
// "data" key.
func dataOf(call any) (json.RawMessage, error) {
	raw, err := json.Marshal(call)
	if err != nil {
		return nil, fmt.Errorf("encoding the tool call: %w", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("decoding the tool call %s: %w", raw, err)
	}
	data, ok := fields["data"]
	if !ok {
		return nil, fmt.Errorf("the tool call carries no structured results: %s", raw)
	}
	return data, nil
}

// expectResultsData checks the results of the data are those of the table,
// in order, and no other.
func expectResultsData(where string, data json.RawMessage, table *godog.Table) error {
	var got struct {
		Results *[]webResultView `json:"results"`
	}
	if err := json.Unmarshal(data, &got); err != nil || got.Results == nil {
		return fmt.Errorf("%s: data %s is not a list of results (%w)", where, data, err)
	}
	want := make([]webResultView, 0, len(table.Rows)-1)
	for _, row := range table.Rows[1:] {
		want = append(want, webResultView{Title: row.Cells[0].Value, URL: row.Cells[1].Value, Snippet: row.Cells[2].Value})
	}
	results := *got.Results
	if len(results) != len(want) {
		return fmt.Errorf("%s: %d results %+v, want %d: %+v", where, len(results), results, len(want), want)
	}
	for i := range want {
		if results[i] != want[i] {
			return fmt.Errorf("%s: result %d is %+v, want %+v", where, i+1, results[i], want[i])
		}
	}
	return nil
}
