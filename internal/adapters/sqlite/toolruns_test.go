package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// run is a tool call saved in a conversation, and its outcome.
type run struct {
	tool  string
	query string
	when  time.Time
	data  string // view data of the result; "" for a failure or a refusal (both an error result)
}

// saveRuns saves a conversation holding these calls, each in an assistant
// message followed by the tool message of its result, as the agent does.
func saveRuns(t *testing.T, store *Store, id, title string, runs ...run) {
	t.Helper()
	conversation := ports.Conversation{ID: ports.ConversationID(id), Title: title, CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(1, 0)}
	for i, run := range runs {
		callID := fmt.Sprintf("call-%d", i+1)
		result := ports.ToolResultPart{CallID: callID, Content: "outcome", IsError: run.data == ""}
		if run.data != "" {
			result.Data = json.RawMessage(run.data)
		}
		conversation.Messages = append(conversation.Messages,
			ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, At: run.when, Parts: []ports.Part{
				ports.ToolCallPart{ID: callID, Name: run.tool, Args: json.RawMessage(`{"query":"` + run.query + `"}`)},
			}},
			ports.Message{Role: ports.RoleTool, Origin: ports.OriginExternal, At: run.when, Parts: []ports.Part{result}},
		)
	}
	if err := store.Save(context.Background(), conversation); err != nil {
		t.Fatal(err)
	}
}

func runQueries(t *testing.T, list []ports.ToolRun) []string {
	t.Helper()
	out := make([]string, len(list))
	for i, run := range list {
		var arguments struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(run.Args, &arguments); err != nil {
			t.Fatalf("args %s: %v", run.Args, err)
		}
		out[i] = string(run.ConversationID) + "/" + arguments.Query
	}
	return out
}

func TestToolRuns(t *testing.T) {
	store, _ := openTest(t)
	ctx := context.Background()
	when := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	const tool = "websearch.search"
	saveRuns(t, store, "mixed", "Mixed bag",
		run{tool: tool, query: "success", when: when, data: `{"results":[{"title":"a"}]}`},
		run{tool: tool, query: "failure", when: when.Add(time.Minute)},
		run{tool: tool, query: "refused by the user", when: when.Add(90 * time.Second)},
		run{tool: "memory.search", query: "other tool", when: when.Add(2 * time.Minute), data: `{"memories":[]}`},
		run{tool: tool, query: "no results", when: when.Add(3 * time.Minute), data: `{"results":[]}`},
	)
	saveRuns(t, store, "old", "",
		run{tool: tool, query: "first old", data: `{"results":[]}`},
		run{tool: tool, query: "second old", data: `{"results":[]}`},
	)
	saveRuns(t, store, "later", "Later", run{tool: tool, query: "latest", when: when.Add(time.Hour), data: `{"results":[]}`})

	list, err := store.ToolRuns(ctx, tool, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"later/latest", "mixed/no results", "mixed/success", "old/second old", "old/first old"}
	if got := runQueries(t, list); !slices.Equal(got, want) {
		t.Fatalf("runs = %q, want %q", got, want)
	}
	first := list[0]
	if first.ConversationTitle != "Later" || first.CallID != "call-1" || !first.At.Equal(when.Add(time.Hour)) ||
		string(first.Data) != `{"results":[]}` {
		t.Errorf("first run = %+v", first)
	}
	if list[2].ConversationTitle != "Mixed bag" || string(list[2].Data) != `{"results":[{"title":"a"}]}` {
		t.Errorf("success run = %+v", list[2])
	}
	if old := list[4]; !old.At.IsZero() || old.ConversationTitle != "" {
		t.Errorf("a run saved without a time: %+v, want a zero time and the empty title", old)
	}

	limited, err := store.ToolRuns(ctx, tool, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := runQueries(t, limited); !slices.Equal(got, want[:2]) {
		t.Errorf("limited runs = %q, want %q", got, want[:2])
	}
	if none, err := store.ToolRuns(ctx, tool, 0); err != nil || none != nil {
		t.Errorf("limit 0: %v, %v", none, err)
	}
	if none, err := store.ToolRuns(ctx, "files.read", 10); err != nil || len(none) != 0 {
		t.Errorf("a tool never run: %v, %v", none, err)
	}
}

func TestToolRunsFailure(t *testing.T) {
	store, _ := openTest(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ToolRuns(context.Background(), "websearch.search", 10); err == nil {
		t.Error("a closed store lists tool runs")
	}
}

// Call ids repeat within a conversation: a local server that sends none
// gets call_0 on every turn. Each result is paired with its own call.
func TestToolRunsRepeatedCallIDs(t *testing.T) {
	store, _ := openTest(t)
	when := time.Date(2026, 11, 21, 8, 0, 0, 0, time.UTC)
	const tool = "websearch.search"
	conversation := ports.Conversation{ID: "local", Title: "Local model", CreatedAt: when, UpdatedAt: when}
	for i, run := range []run{
		{tool: tool, query: "A", data: `{"results":[{"title":"a"}]}`},
		{tool: "memory.search", query: "claire", data: `{"memories":[]}`},
		{tool: tool, query: "B", data: `{"results":[{"title":"b"}]}`},
	} {
		when := when.Add(time.Duration(i) * time.Minute)
		conversation.Messages = append(conversation.Messages,
			ports.Message{Role: ports.RoleAssistant, Origin: ports.OriginModel, At: when, Parts: []ports.Part{
				ports.ToolCallPart{ID: "call_0", Name: run.tool, Args: json.RawMessage(`{"query":"` + run.query + `"}`)},
			}},
			ports.Message{Role: ports.RoleTool, Origin: ports.OriginExternal, At: when, Parts: []ports.Part{
				ports.ToolResultPart{CallID: "call_0", Content: "outcome", Data: json.RawMessage(run.data)},
			}},
		)
	}
	if err := store.Save(context.Background(), conversation); err != nil {
		t.Fatal(err)
	}
	list, err := store.ToolRuns(context.Background(), tool, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := runQueries(t, list); !slices.Equal(got, []string{"local/B", "local/A"}) {
		t.Fatalf("runs = %q, want B then A, once each", got)
	}
	if string(list[0].Data) != `{"results":[{"title":"b"}]}` || string(list[1].Data) != `{"results":[{"title":"a"}]}` {
		t.Errorf("data = %s, %s; want each search's own results", list[0].Data, list[1].Data)
	}
}
