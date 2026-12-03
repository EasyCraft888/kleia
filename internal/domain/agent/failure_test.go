package agent_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// The marker of a failed turn carries the code the error has, else the
// loop's own, else internal (ADR 0089).
func TestFailureGivesTheMarkerItsCode(t *testing.T) {
	cases := map[string]struct {
		err    error
		code   errcode.Code
		params map[string]string
	}{
		"cancelled":  {fmt.Errorf("agent: %w", context.Canceled), errcode.Cancelled, nil},
		"turn limit": {&agent.TurnLimitError{Max: 20}, errcode.AgentTurnLimit, map[string]string{"max": "20"}},
		"coded":      {fmt.Errorf("session: %w", errcode.New(errcode.AgentBusy)), errcode.AgentBusy, nil},
		"unknown":    {errors.New("disk full"), errcode.Internal, nil},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			part := agent.Failure(test.err)
			if part.Code != string(test.code) || len(part.Params) != len(test.params) || part.Params["max"] != test.params["max"] {
				t.Fatalf("Failure(%v) = %+v, expected %s %v", test.err, part, test.code, test.params)
			}
		})
	}
	// A model failure, through the loop.
	failing, _ := agent.New(llmtest.New(llmtest.Fail(errors.New("overloaded"), true)), nil, agent.Config{})
	err := failing.Send(context.Background(), &ports.Conversation{}, "?")
	if part := agent.Failure(err); part.Code != string(errcode.ModelFailed) {
		t.Fatalf("model failure: %+v", part)
	}
	if _, ok := agent.Code(errors.New("other")); ok {
		t.Fatal("an unknown error has a loop code")
	}
}

// retryHint is a provider's answer that asked to wait (Retry-After).
type retryHint struct{ delay time.Duration }

func (hint retryHint) Error() string                     { return "429 Too Many Requests" }
func (hint retryHint) RetryAfter() (time.Duration, bool) { return hint.delay, true }

// A model failure whose cause the adapter named gets the cause's code, with
// the provider and, for a rate limit, the delay asked for in whole seconds
// (F1-2); one without a named cause stays model.failed, without params.
func TestCodeNamesTheCauseOfAModelFailure(t *testing.T) {
	named := func(provider string, sentinel, cause error) error {
		return &ports.ModelError{Provider: provider, Err: fmt.Errorf("%w: %w", sentinel, cause)}
	}
	cause := errors.New("HTTP error")
	cases := map[string]struct {
		err    error
		code   errcode.Code
		params map[string]string
	}{
		"unauthorized":      {named("anthropic", ports.ErrModelUnauthorized, cause), errcode.ModelUnauthorized, map[string]string{"provider": "anthropic"}},
		"unreachable":       {named("lmstudio", ports.ErrModelUnreachable, cause), errcode.ModelUnreachable, map[string]string{"provider": "lmstudio"}},
		"timeout":           {named("lmstudio", ports.ErrModelTimeout, cause), errcode.ModelUnreachable, map[string]string{"provider": "lmstudio", "reason": "timeout"}},
		"rate limited":      {named("openai", ports.ErrModelRateLimited, cause), errcode.ModelRateLimited, map[string]string{"provider": "openai"}},
		"rate limited, 30s": {named("anthropic", ports.ErrModelRateLimited, retryHint{30 * time.Second}), errcode.ModelRateLimited, map[string]string{"provider": "anthropic", "retry_after": "30"}},
		"rounded up":        {named("anthropic", ports.ErrModelRateLimited, retryHint{1400 * time.Millisecond}), errcode.ModelRateLimited, map[string]string{"provider": "anthropic", "retry_after": "2"}},
		"no delay":          {named("anthropic", ports.ErrModelRateLimited, retryHint{0}), errcode.ModelRateLimited, map[string]string{"provider": "anthropic"}},
		"context too long":  {named("openrouter", ports.ErrModelContextTooLong, cause), errcode.ModelContextTooLong, map[string]string{"provider": "openrouter"}},
		"not found":         {named("ollama", ports.ErrModelNotFound, cause), errcode.ModelNotFound, map[string]string{"provider": "ollama"}},
		"no provider":       {&ports.ModelError{Err: ports.ErrModelNotFound}, errcode.ModelNotFound, nil},
		"bare sentinel":     {ports.ErrModelUnauthorized, errcode.ModelUnauthorized, nil},
		"unclassified":      {&ports.ModelError{Provider: "anthropic", Err: cause}, errcode.ModelFailed, nil},
		// A delay asked for outside a rate limit is not a param.
		"delay elsewhere": {named("anthropic", ports.ErrModelUnreachable, retryHint{time.Second}), errcode.ModelUnreachable, map[string]string{"provider": "anthropic"}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			coded, ok := agent.Code(fmt.Errorf("after 2 attempts: %w", test.err))
			if !ok || coded.Code != test.code || !maps.Equal(coded.Params, test.params) {
				t.Fatalf("Code(%v) = %v %v, expected %s %v", test.err, coded, ok, test.code, test.params)
			}
		})
	}
	// Through the loop, the named cause wins over model.failed and reaches
	// the marker.
	failing, _ := agent.New(llmtest.New(llmtest.Fail(named("anthropic", ports.ErrModelRateLimited, retryHint{30 * time.Second}), true)), nil, agent.Config{})
	err := failing.Send(context.Background(), &ports.Conversation{}, "?")
	part := agent.Failure(err)
	if part.Code != string(errcode.ModelRateLimited) || !maps.Equal(part.Params, map[string]string{"provider": "anthropic", "retry_after": "30"}) {
		t.Fatalf("marker of a rate-limited turn: %+v", part)
	}
}

// Resume needs a history whose last message the model reads waits for its
// answer: a user message or tool results.
func TestResumeRefusesAHistoryThatDoesNotWait(t *testing.T) {
	llm := llmtest.New(llmtest.Text("never"))
	resumer, _ := agent.New(llm, nil, agent.Config{})
	answered := &ports.Conversation{Messages: []ports.Message{
		conversation.UserMessage("hello"),
		{Role: ports.RoleAssistant, Origin: ports.OriginModel, Parts: []ports.Part{ports.TextPart{Text: "Hello."}}},
		// A marker is left out: the last message read is the answer.
		conversation.FailureMessage(ports.TurnFailurePart{Code: "model.failed"}),
	}}
	for name, conv := range map[string]*ports.Conversation{"answered": answered, "empty": {}} {
		err := resumer.Resume(context.Background(), conv)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.AgentNotResumable {
			t.Errorf("%s: Resume = %v, expected agent.not_resumable", name, err)
		}
	}
	if err := resumer.Resume(context.Background(), nil); err == nil {
		t.Error("Resume without a conversation succeeded")
	}
	if len(llm.Requests()) != 0 {
		t.Fatal("the model was called")
	}
}

// Resume after the turn limit gets a fresh budget of model calls, on top of
// the history, which keeps every tool result.
func TestResumeGetsAFreshBudget(t *testing.T) {
	env := newToolEnv(t, command.Deps{}, []string{"*", "auto"}, handler("files.read", command.ReadOnly, command.Trusted, "x"))
	llm := llmtest.New()
	for index := range 10 {
		llm.Push(llmtest.Calls("", llmtest.Call(fmt.Sprintf("call-%d", index), "files.read", `{}`)))
	}
	looping, _ := agent.New(llm, env.registry, agent.Config{MaxTurns: 3})
	conv := &ports.Conversation{}
	if err := looping.Send(context.Background(), conv, "loop"); !errors.Is(err, agent.ErrTurnLimit) {
		t.Fatalf("Send = %v", err)
	}
	if err := looping.Resume(context.Background(), conv); !errors.Is(err, agent.ErrTurnLimit) {
		t.Fatalf("Resume = %v", err)
	}
	requests := llm.Requests()
	if len(requests) != 6 {
		t.Fatalf("%d model calls, expected 3 then 3 more", len(requests))
	}
	// The first call of the resume reads the whole history: 1 + 3 × 2.
	if count := len(requests[3].Messages); count != 7 {
		t.Errorf("the resume's first request holds %d messages, expected 7", count)
	}
}

// A stop during the model's answer keeps none of the text already streamed.
func TestCancelledAnswerKeepsNoStreamedText(t *testing.T) {
	llm := llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Your week was "}))
	streaming, _ := agent.New(llm, nil, agent.Config{})
	ctx, cancel := context.WithCancel(context.Background())
	conv := &ports.Conversation{}
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	if err := streaming.Send(ctx, conv, "Summarise my week"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Send = %v", err)
	}
	if len(conv.Messages) != 1 || conv.Messages[0].Role != ports.RoleUser {
		t.Fatalf("history %+v, expected the user's message alone", conv.Messages)
	}
}
