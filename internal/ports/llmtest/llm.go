// Package llmtest provides a scripted fake LLM for domain tests:
// a scenario describes, turn by turn, what the model answers (text, tool
// calls, errors), and the fake LLM records the requests it receives.
package llmtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrScenarioExhausted is returned by Complete when the scenario has no more
// turns to play.
var ErrScenarioExhausted = errors.New("llmtest: scenario exhausted")

// ErrFailureMarker is returned by Complete when a request carries a failure
// marker (ports.TurnFailurePart): no provider may ever receive one (ADR 0089).
var ErrFailureMarker = errors.New("llmtest: a failure marker was sent to the model")

// Turn is the model's answer to a request.
type Turn struct {
	Events []ports.Event // emitted in order
	Err    error         // returned by Complete, without a stream
	// Block suspends the stream after the events until the context is
	// cancelled, then ends it with Done{StopCancelled}.
	Block bool
}

// Text is a turn that answers with text, split into chunks.
func Text(chunks ...string) Turn {
	events := make([]ports.Event, 0, len(chunks)+1)
	for _, c := range chunks {
		events = append(events, ports.TextDelta{Text: c})
	}
	return Turn{Events: append(events, ports.Done{Reason: ports.StopEndTurn, Usage: ports.Usage{InputTokens: 10, OutputTokens: 5}})}
}

// Calls is a turn that requests one or more tool calls, preceded
// by an optional text.
func Calls(text string, calls ...ports.ToolCall) Turn {
	var events []ports.Event
	if text != "" {
		events = append(events, ports.TextDelta{Text: text})
	}
	for _, c := range calls {
		events = append(events, c)
	}
	return Turn{Events: append(events, ports.Done{Reason: ports.StopToolUse, Usage: ports.Usage{InputTokens: 10, OutputTokens: 5}})}
}

// Call builds a tool call.
func Call(id, name, args string) ports.ToolCall {
	return ports.ToolCall{ID: id, Name: name, Args: json.RawMessage(args)}
}

// Fail is a turn whose stream ends on an error.
func Fail(err error, retryable bool) Turn {
	return Turn{Events: []ports.Event{ports.Failure{Err: err, Retryable: retryable}}}
}

// Refuse is a turn where Complete fails immediately.
func Refuse(err error) Turn {
	return Turn{Err: err}
}

// Hang is a turn that emits its events then waits for cancellation.
func Hang(events ...ports.Event) Turn {
	return Turn{Events: events, Block: true}
}

// LLM is a scripted fake LLM, safe for concurrent use.
type LLM struct {
	mu       sync.Mutex
	turns    []Turn
	requests []ports.Request
	caps     ports.Capabilities
}

// New creates a fake LLM that plays the turns in order. By default, it handles
// tools and images, with a context window of 200,000 tokens.
func New(turns ...Turn) *LLM {
	return &LLM{turns: turns, caps: ports.Capabilities{Tools: true, Images: true, ContextWindow: 200_000}}
}

// WithCapabilities replaces the announced capabilities.
func (l *LLM) WithCapabilities(c ports.Capabilities) *LLM {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.caps = c
	return l
}

// Push appends turns to the end of the scenario.
func (l *LLM) Push(turns ...Turn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.turns = append(l.turns, turns...)
}

// Capabilities implements ports.LLM.
func (l *LLM) Capabilities() ports.Capabilities {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.caps
}

// Complete implements ports.LLM.
func (l *LLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	l.mu.Lock()
	l.requests = append(l.requests, clone(req))
	if carriesFailure(req.Messages) {
		l.mu.Unlock()
		return nil, ErrFailureMarker
	}
	if len(l.turns) == 0 {
		l.mu.Unlock()
		return nil, ErrScenarioExhausted
	}
	turn := l.turns[0]
	l.turns = l.turns[1:]
	l.mu.Unlock()

	if turn.Err != nil {
		return nil, fmt.Errorf("llmtest: %w", turn.Err)
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		for _, e := range turn.Events {
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
		if turn.Block {
			<-ctx.Done()
			select {
			case out <- ports.Done{Reason: ports.StopCancelled}:
			default:
			}
		}
	}()
	return out, nil
}

// Requests returns a copy of the requests received.
func (l *LLM) Requests() []ports.Request {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.requests)
}

// LastRequest returns the last request received.
func (l *LLM) LastRequest() (ports.Request, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.requests) == 0 {
		return ports.Request{}, false
	}
	return l.requests[len(l.requests)-1], true
}

// Remaining returns the number of turns left to play.
func (l *LLM) Remaining() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.turns)
}

// clone copies the slices of the request, so that later changes
// to the history by the caller do not alter the recording.
func clone(req ports.Request) ports.Request {
	req.Messages = slices.Clone(req.Messages)
	for i := range req.Messages {
		req.Messages[i].Parts = slices.Clone(req.Messages[i].Parts)
	}
	req.Tools = slices.Clone(req.Tools)
	return req
}

// carriesFailure tells whether messages hold a failure marker.
func carriesFailure(messages []ports.Message) bool {
	for _, message := range messages {
		for _, part := range message.Parts {
			if _, ok := part.(ports.TurnFailurePart); ok {
				return true
			}
		}
	}
	return false
}
