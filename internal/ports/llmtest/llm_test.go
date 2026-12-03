package llmtest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

var _ ports.LLM = (*llmtest.LLM)(nil)

func drain(t *testing.T, ch <-chan ports.Event) []ports.Event {
	t.Helper()
	var out []ports.Event
	for e := range ch {
		out = append(out, e)
	}
	return out
}

func TestScenarioPlaysTurnsInOrder(t *testing.T) {
	boom := errors.New("network")
	llm := llmtest.New(
		llmtest.Text("Bon", "jour"),
		llmtest.Calls("Je cherche.", llmtest.Call("1", "files.read", `{"path":"a"}`), llmtest.Call("2", "notes.read", `{}`)),
		llmtest.Fail(boom, true),
		llmtest.Refuse(boom),
	)
	ctx := context.Background()

	ch, err := llm.Complete(ctx, ports.Request{Model: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, ch)
	if len(events) != 3 || events[0] != (ports.TextDelta{Text: "Bon"}) {
		t.Fatalf("tour 1 : %#v", events)
	}
	if done, ok := events[2].(ports.Done); !ok || done.Reason != ports.StopEndTurn {
		t.Errorf("tour 1: fin = %#v", events[2])
	}

	ch, _ = llm.Complete(ctx, ports.Request{Model: "m2"})
	events = drain(t, ch)
	if call, ok := events[1].(ports.ToolCall); !ok || call.Name != "files.read" || len(events) != 4 {
		t.Fatalf("tour 2 : %#v", events)
	}

	ch, _ = llm.Complete(ctx, ports.Request{})
	events = drain(t, ch)
	if f, ok := events[0].(ports.Failure); !ok || !f.Retryable || !errors.Is(f.Err, boom) {
		t.Fatalf("tour 3 : %#v", events)
	}

	if _, err := llm.Complete(ctx, ports.Request{}); !errors.Is(err, boom) {
		t.Fatalf("tour 4 : %v", err)
	}
	if _, err := llm.Complete(ctx, ports.Request{}); !errors.Is(err, llmtest.ErrScenarioExhausted) {
		t.Fatalf("scenario exhausted: %v", err)
	}
	if reqs := llm.Requests(); len(reqs) != 5 || reqs[0].Model != "m1" || reqs[1].Model != "m2" {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestRequestsAreCopied(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"))
	msgs := []ports.Message{{Role: ports.RoleUser, Parts: []ports.Part{ports.TextPart{Text: "a"}}}}
	ch, _ := llm.Complete(context.Background(), ports.Request{Messages: msgs})
	drain(t, ch)
	msgs[0].Parts[0] = ports.TextPart{Text: "modified"}
	req, _ := llm.LastRequest()
	if req.Messages[0].Parts[0] != (ports.TextPart{Text: "a"}) {
		t.Error("the recorded request was modified")
	}
}

func TestHangWaitsForCancellation(t *testing.T) {
	llm := llmtest.New(llmtest.Hang(ports.TextDelta{Text: "…"}))
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := llm.Complete(ctx, ports.Request{})
	if err != nil {
		t.Fatal(err)
	}
	if e := <-ch; e != (ports.TextDelta{Text: "…"}) {
		t.Fatalf("first event = %#v", e)
	}
	select {
	case e := <-ch:
		t.Fatalf("event before cancellation: %#v", e)
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	for range ch {
	}
}

func TestCapabilities(t *testing.T) {
	llm := llmtest.New().WithCapabilities(ports.Capabilities{ContextWindow: 8000})
	if c := llm.Capabilities(); c.Tools || c.ContextWindow != 8000 {
		t.Errorf("capabilities = %+v", c)
	}
}

func TestARequestCarryingAFailureMarkerIsRefused(t *testing.T) {
	llm := llmtest.New(llmtest.Text("ok"))
	marker := ports.Message{Role: ports.RoleAssistant, Parts: []ports.Part{ports.TurnFailurePart{Code: "model.failed"}}}
	if _, err := llm.Complete(context.Background(), ports.Request{Messages: []ports.Message{marker}}); !errors.Is(err, llmtest.ErrFailureMarker) {
		t.Fatalf("a request carrying a marker: %v, expected ErrFailureMarker", err)
	}
	// The refusal does not consume the scenario's turn.
	channel, err := llm.Complete(context.Background(), ports.Request{})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, channel)
}
