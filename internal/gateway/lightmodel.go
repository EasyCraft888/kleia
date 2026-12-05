package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultLightModelRate is the light model calls one identity may make per
// minute when KLEIA_TOOLKIT_LIGHT_MODEL_RATE is unset.
const DefaultLightModelRate = 30

// noThink is Qwen3's soft switch that turns its thinking off, put before
// the system prompt (ADR 0098: thinking off).
const noThink = "/no_think"

// The reasoning block a thinking model may still open its answer with.
const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// LightRequest is a call of the light model: the feature's prompt and its
// text messages, user or assistant. MaxTokens bounds the answer: 0 or
// more than ports.LightModelMaxAnswerTokens is that cap.
type LightRequest struct {
	System    string
	Messages  []LightMessage
	MaxTokens int
}

// LightMessage is one text message of a LightRequest.
type LightMessage struct {
	Role ports.Role
	Text string
}

// LightAnswer is the light model's answer and the upstream's counts.
type LightAnswer struct {
	Text         string
	InputTokens  int
	OutputTokens int
}

// lightModelState is the light model's per-identity rate limit and its log.
// The limit is a token bucket of rate calls, refilled at rate per minute,
// kept as each identity's theoretical arrival time (GCRA): exact, in whole
// durations.
type lightModelState struct {
	rate     int           // calls per minute per identity, the bucket's size
	interval time.Duration // the time one call takes to refill
	now      func() time.Time
	log      *slog.Logger

	mu      sync.Mutex
	arrival map[Identity]time.Time
}

func newLightModelState(dependencies Dependencies) *lightModelState {
	state := &lightModelState{
		rate: dependencies.LightModelRate, now: dependencies.Now, log: dependencies.Log, arrival: map[Identity]time.Time{},
	}
	if state.rate <= 0 {
		state.rate = DefaultLightModelRate
	}
	state.interval = time.Minute / time.Duration(state.rate)
	if state.now == nil {
		state.now = time.Now
	}
	if state.log == nil {
		state.log = slog.Default()
	}
	return state
}

// take spends one call of identity's bucket; when it is empty, it returns
// the whole seconds, rounded up, until the next call is allowed.
func (state *lightModelState) take(identity Identity) (int, bool) {
	state.mu.Lock()
	defer state.mu.Unlock()
	now := state.now()
	next := state.arrival[identity]
	if next.Before(now) {
		next = now
	}
	next = next.Add(state.interval)
	if over := next.Sub(now) - time.Duration(state.rate)*state.interval; over > 0 {
		return int((over + time.Second - 1) / time.Second), false
	}
	state.arrival[identity] = next
	return 0, true
}

// CompleteLight asks the light model upstream (ADR 0098). The input, the
// system prompt and every message's text each estimated with
// ports.TextTokens, is at most ports.LightModelMaxInputTokens
// (light_model.input_too_long {limit} otherwise, the upstream never
// called); the answer is capped at ports.LightModelMaxAnswerTokens; each
// identity makes at most the rate's calls per minute
// (light_model.rate_limited {retry_after}). Thinking is off and a leftover
// reasoning block is dropped from the answer. Neither the prompt nor the
// answer is ever logged: one line with the counts and the duration.
func (gateway *Gateway) CompleteLight(ctx context.Context, request LightRequest) (LightAnswer, error) {
	if gateway.upstreams.LightModel == nil {
		return LightAnswer{}, notConfigured(ports.CapabilityLightModel)
	}
	if tokens := lightInputTokens(request); tokens > ports.LightModelMaxInputTokens {
		return LightAnswer{}, fmt.Errorf("gateway: light model input of %d tokens: %w", tokens, errcode.Wrap(
			errcode.LightModelInputTooLong, ports.ErrModelContextTooLong, "limit", strconv.Itoa(ports.LightModelMaxInputTokens)))
	}
	identity, _ := IdentityFrom(ctx)
	if wait, ok := gateway.lightModel.take(identity); !ok {
		return LightAnswer{}, fmt.Errorf("gateway: light model: %w", errcode.Wrap(
			errcode.LightModelRateLimited, ports.ErrModelRateLimited, "retry_after", strconv.Itoa(wait)))
	}
	start := gateway.lightModel.now()
	answer, err := gateway.callLight(ctx, request)
	duration := gateway.lightModel.now().Sub(start).Milliseconds()
	if err != nil {
		gateway.lightModel.log.Warn("light model: no answer", "duration_ms", duration, "code", failureCode(err))
		return LightAnswer{}, fmt.Errorf("gateway: light model: %w", err)
	}
	gateway.lightModel.log.Info("light model: answered", "duration_ms", duration,
		"input_tokens", answer.InputTokens, "output_tokens", answer.OutputTokens)
	return answer, nil
}

// lightInputTokens is the estimate of request's input: its system prompt
// and each message's text, each counted on its own, as the desktop cuts it.
func lightInputTokens(request LightRequest) int {
	total := ports.TextTokens(int64(len(request.System)))
	for _, message := range request.Messages {
		total += ports.TextTokens(int64(len(message.Text)))
	}
	return total
}

// callLight makes the upstream call, with no tool, and reads its stream.
func (gateway *Gateway) callLight(ctx context.Context, request LightRequest) (LightAnswer, error) {
	maxTokens := request.MaxTokens
	if maxTokens <= 0 || maxTokens > ports.LightModelMaxAnswerTokens {
		maxTokens = ports.LightModelMaxAnswerTokens
	}
	system := noThink
	if request.System != "" {
		system += "\n" + request.System
	}
	upstreamRequest := ports.Request{Model: gateway.upstreams.LightModelName, System: system, MaxTokens: maxTokens}
	for _, message := range request.Messages {
		origin := ports.OriginUser
		if message.Role == ports.RoleAssistant {
			origin = ports.OriginModel
		}
		upstreamRequest.Messages = append(upstreamRequest.Messages, ports.Message{
			Role: message.Role, Origin: origin, Parts: []ports.Part{ports.TextPart{Text: message.Text}},
		})
	}
	events, err := gateway.upstreams.LightModel.Complete(ctx, upstreamRequest)
	if err != nil {
		return LightAnswer{}, err //nolint:wrapcheck // wrapped by CompleteLight
	}
	var text strings.Builder
	var answer LightAnswer
	var failure error
	for event := range events {
		switch event := event.(type) {
		case ports.TextDelta:
			text.WriteString(event.Text)
		case ports.Done:
			answer.InputTokens, answer.OutputTokens = event.Usage.InputTokens, event.Usage.OutputTokens
		case ports.Failure:
			failure = event.Err
		}
	}
	if err := ctx.Err(); err != nil {
		return LightAnswer{}, err //nolint:wrapcheck // wrapped by CompleteLight
	}
	if failure != nil {
		return LightAnswer{}, failure
	}
	answer.Text = withoutReasoning(text.String())
	return answer, nil
}

// withoutReasoning drops a reasoning block from an answer: everything from
// <think> to its </think>, or to the end when the block is not closed (an
// answer cut by the cap), and the spaces around what is left.
func withoutReasoning(text string) string {
	for {
		start := strings.Index(text, thinkOpen)
		if start < 0 {
			break
		}
		end := strings.Index(text[start:], thinkClose)
		if end < 0 {
			text = text[:start]
			break
		}
		text = text[:start] + text[start+end+len(thinkClose):]
	}
	return strings.TrimSpace(text)
}

// failureCode names a failure for the log: its error code, the
// context's end, or the model sentinel it wraps; never its text.
func failureCode(err error) string {
	if coded, ok := errcode.As(err); ok {
		return string(coded.Code)
	}
	for _, known := range []struct {
		err  error
		code string
	}{
		{context.Canceled, "cancelled"},
		{context.DeadlineExceeded, "timeout"},
		{ports.ErrModelTimeout, "timeout"},
		{ports.ErrModelUnreachable, string(errcode.ModelUnreachable)},
		{ports.ErrModelRateLimited, string(errcode.ModelRateLimited)},
		{ports.ErrModelContextTooLong, string(errcode.ModelContextTooLong)},
		{ports.ErrModelNotFound, string(errcode.ModelNotFound)},
		{ports.ErrModelUnauthorized, string(errcode.ModelUnauthorized)},
	} {
		if errors.Is(err, known.err) {
			return known.code
		}
	}
	return string(errcode.ModelFailed)
}
