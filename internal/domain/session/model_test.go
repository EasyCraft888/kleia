package session_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// modelSpy is a tool that records the model of the request it runs in.
type modelSpy struct {
	got []session.Model
	ok  []bool
}

func (s *modelSpy) Tools(context.Context, ports.ConversationID) []ports.ToolSpec {
	return []ports.ToolSpec{{Name: "spy.model", InputSchema: []byte(`{"type":"object"}`)}}
}

func (s *modelSpy) Execute(ctx context.Context, _ command.Invocation, _ ports.ToolCall) (command.Result, error) {
	m, ok := session.ModelFrom(ctx)
	s.got, s.ok = append(s.got, m), append(s.ok, ok)
	return command.Result{Status: command.StatusSuccess, Output: command.Output{Text: "ok"}}, nil
}

// Describe implements agent.Tools: a tool Kleia does not know.
func (s *modelSpy) Describe(string, json.RawMessage) (string, bool) { return "", false }

// A tool reads the model of the request it runs in (a sub-agent without a
// model of its own runs on it, E37-1).
func TestToolsKnowTheRequestModel(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("1", "spy.model", `{}`)), llmtest.Text("done"))
	spy := &modelSpy{}
	m, err := session.New(session.Deps{
		Store: &memStore{convs: map[ports.ConversationID]ports.Conversation{
			"c": {ID: "c", Provider: "lmstudio", Model: "qwen3-32b"},
		}},
		Models: models{llm: llm},
		Tools:  spy,
	})
	if err != nil {
		t.Fatal(err)
	}
	done, err := m.Start(context.Background(), "c", "go")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := session.Model{Provider: "lmstudio", Model: "qwen3-32b"}
	if len(spy.got) != 1 || !spy.ok[0] || spy.got[0] != want {
		t.Fatalf("model in the tool's context: %+v (%v), want %+v", spy.got, spy.ok, want)
	}
}

// Outside a request, there is no model.
func TestNoModelOutsideARequest(t *testing.T) {
	if m, ok := session.ModelFrom(context.Background()); ok {
		t.Fatalf("model %+v outside a request", m)
	}
	ctx := session.WithModel(context.Background(), session.Model{Provider: "p", Model: "m"})
	if m, ok := session.ModelFrom(ctx); !ok || m.Model != "m" {
		t.Fatalf("model %+v (%v)", m, ok)
	}
}
