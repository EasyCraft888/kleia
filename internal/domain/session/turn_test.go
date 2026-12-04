package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// background is a tool that starts work in the message's scope: the work
// waits for the end of the message, then leaves its data and usage.
type background struct {
	mu      sync.Mutex
	callIDs []string
	scope   ports.TurnScope
	ended   chan struct{}
}

func (b *background) Tools(context.Context, ports.ConversationID) []ports.ToolSpec {
	return []ports.ToolSpec{{Name: "bg.start", InputSchema: json.RawMessage(`{"type":"object"}`)}}
}

// Describe implements agent.Tools: a tool Kleia does not know.
func (b *background) Describe(string, json.RawMessage) (string, bool) { return "", false }

func (b *background) Execute(ctx context.Context, inv command.Invocation, _ ports.ToolCall) (command.Result, error) {
	scope, ok := ports.TurnScopeFrom(ctx)
	if !ok {
		return command.Result{Status: command.StatusFailed, Note: "no scope"}, nil
	}
	b.mu.Lock()
	b.callIDs = append(b.callIDs, inv.CallID)
	b.scope = scope
	b.mu.Unlock()
	started := scope.Go(ctx, inv.CallID, func(fctx context.Context) ports.LateResult {
		<-fctx.Done()
		close(b.ended)
		return ports.LateResult{
			Usage: []ports.MessageUsage{{Provider: "openai", Model: "gpt", InputTokens: 7}},
			Data:  json.RawMessage(`{"state":"stopped"}`),
		}
	})
	if !started {
		return command.Result{Status: command.StatusFailed, Note: "refused"}, nil
	}
	return command.Result{Status: command.StatusSuccess, Output: command.Output{Text: "started", Data: json.RawMessage(`{"state":"running"}`)}}, nil
}

func withBackground(t *testing.T, llm ports.LLM) (*session.Manager, *memStore, *usage, *background) {
	t.Helper()
	store := &memStore{convs: map[ports.ConversationID]ports.Conversation{"c": {ID: "c"}}}
	u := &usage{}
	b := &background{ended: make(chan struct{})}
	m, err := session.New(session.Deps{
		Store: store, Usage: u, Tools: b,
		Models: models{llm: llm, def: &session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, store, u, b
}

// lateResult is the saved result of the call t1.
func lateResult(t *testing.T, store *memStore) ports.ToolResultPart {
	t.Helper()
	for _, msg := range store.convs["c"].Messages {
		for _, p := range msg.Parts {
			if r, ok := p.(ports.ToolResultPart); ok && r.CallID == "t1" {
				return r
			}
		}
	}
	t.Fatal("no result of t1 saved")
	return ports.ToolResultPart{}
}

// The work a tool started lives until the message ends; what it left is
// on the tool's result when the conversation is saved, and the session
// records only its own calls.
func TestTurnScopeWritesTheLateResultBeforeTheSave(t *testing.T) {
	m, store, u, b := withBackground(t, llmtest.New(llmtest.Calls("", llmtest.Call("t1", "bg.start", `{}`)), llmtest.Text("ok")))
	done, err := m.Start(context.Background(), "c", "go")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.ended:
	default:
		t.Fatal("the work was not ended with the message")
	}
	r := lateResult(t, store)
	if string(r.Data) != `{"state":"stopped"}` || len(r.Usage) != 1 || r.Usage[0].InputTokens != 7 || r.Content != "started" {
		t.Fatalf("result %+v", r)
	}
	if len(u.recorded) != 2 {
		t.Fatalf("recorded %+v", u.recorded)
	}
	if len(b.callIDs) != 1 || b.callIDs[0] != "t1" {
		t.Fatalf("call ids %q", b.callIDs)
	}
	// Once the message ended, new work is refused, never run.
	ran := false
	if b.scope.Go(context.Background(), "late", func(context.Context) ports.LateResult {
		ran = true
		return ports.LateResult{}
	}) || ran {
		t.Fatal("work started after the end of the message")
	}
}

// A cancelled message still closes its scope: the work is cancelled,
// waited for, and its result written before the save.
func TestTurnScopeClosesOnACancelledMessage(t *testing.T) {
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("t1", "bg.start", `{}`)), llmtest.Hang())
	m, store, _, b := withBackground(t, llm)
	done, err := m.Start(context.Background(), "c", "go")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(llm.Requests()) < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the model was not called again")
		}
		time.Sleep(time.Millisecond)
	}
	m.Cancel("c")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("outcome %v", err)
	}
	<-b.ended
	if r := lateResult(t, store); string(r.Data) != `{"state":"stopped"}` || len(r.Usage) != 1 {
		t.Fatalf("result %+v", r)
	}
	if m.Running("c") {
		t.Fatal("still running")
	}
}
