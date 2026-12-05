package gateway_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// lightClock is a clock the tests move by hand.
type lightClock struct {
	mu  sync.Mutex
	now time.Time
}

func (clock *lightClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *lightClock) advance(duration time.Duration) {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	clock.now = clock.now.Add(duration)
}

type lightSetup struct {
	gateway *gateway.Gateway
	model   *llmtest.LLM
	clock   *lightClock
	log     *bytes.Buffer
}

func withLightModel(rate int, turns ...llmtest.Turn) lightSetup {
	model := llmtest.New(turns...)
	clock := &lightClock{now: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	log := &bytes.Buffer{}
	toolkitGateway := gateway.New(gateway.Dependencies{
		Upstreams: gateway.Upstreams{LightModel: model}, LightModelRate: rate, Now: clock.Now,
		Log: slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	return lightSetup{gateway: toolkitGateway, model: model, clock: clock, log: log}
}

func lightRequest(text string) gateway.LightRequest {
	return gateway.LightRequest{System: "Write a title.", Messages: []gateway.LightMessage{{Role: ports.RoleUser, Text: text}}}
}

func TestInfoListsTheLightModelOnlyWhenConfigured(t *testing.T) {
	setup := withLightModel(0)
	if got := setup.gateway.Info().Capabilities; !slices.Equal(got, []ports.Capability{ports.CapabilityLightModel}) {
		t.Errorf("capabilities %v", got)
	}
	if got := gateway.New(gateway.Dependencies{}).Info().Capabilities; slices.Contains(got, ports.CapabilityLightModel) {
		t.Errorf("no upstream: %v", got)
	}
}

func TestCompleteLightWithoutUpstreamIsNotConfigured(t *testing.T) {
	_, err := gateway.New(gateway.Dependencies{}).CompleteLight(context.Background(), lightRequest("hello"))
	coded, ok := errcode.As(err)
	if !errors.Is(err, gateway.ErrNotConfigured) || !ok || coded.Code != errcode.SettingsProviderUnsupported ||
		coded.Params["capability"] != string(ports.CapabilityLightModel) {
		t.Errorf("error %v", err)
	}
}

func TestCompleteLightAnswersWithThinkingOffAndCounts(t *testing.T) {
	setup := withLightModel(0, llmtest.Text("<think>\n\n</think>\n\n", " A short title "))
	request := lightRequest("hello")
	request.Messages = append(request.Messages, gateway.LightMessage{Role: ports.RoleAssistant, Text: "hi"})
	answer, err := setup.gateway.CompleteLight(context.Background(), request)
	if err != nil || answer != (gateway.LightAnswer{Text: "A short title", InputTokens: 10, OutputTokens: 5}) {
		t.Fatalf("answer %+v, %v", answer, err)
	}
	sent := setup.model.Requests()[0]
	if !strings.HasPrefix(sent.System, "/no_think\n") || !strings.HasSuffix(sent.System, "Write a title.") ||
		sent.Model != ports.ToolkitLightModel || len(sent.Tools) != 0 || len(sent.Messages) != 2 ||
		sent.Messages[1].Role != ports.RoleAssistant || sent.Messages[1].Origin != ports.OriginModel {
		t.Errorf("request %+v", sent)
	}
}

func TestCompleteLightCapsTheAnswerWhateverIsAsked(t *testing.T) {
	for _, asked := range []int{0, -3, 151, 100000, 40} {
		setup := withLightModel(0, llmtest.Text("ok"))
		request := lightRequest("hello")
		request.MaxTokens = asked
		if _, err := setup.gateway.CompleteLight(context.Background(), request); err != nil {
			t.Fatal(err)
		}
		want := ports.LightModelMaxAnswerTokens
		if asked == 40 {
			want = 40
		}
		if got := setup.model.Requests()[0].MaxTokens; got != want {
			t.Errorf("asked %d: sent %d, want %d", asked, got, want)
		}
	}
}

func TestCompleteLightRefusesAnInputOverTheCap(t *testing.T) {
	setup := withLightModel(0, llmtest.Text("ok"))
	// The system prompt (4 tokens) and 1,996 tokens: the cap exactly.
	request := gateway.LightRequest{System: "1234567890123456", Messages: []gateway.LightMessage{
		{Role: ports.RoleUser, Text: strings.Repeat("a", 4*1000)},
		{Role: ports.RoleUser, Text: strings.Repeat("b", 4*996)},
	}}
	if _, err := setup.gateway.CompleteLight(context.Background(), request); err != nil {
		t.Fatalf("at the cap: %v", err)
	}
	request.Messages[1].Text += "c"
	_, err := setup.gateway.CompleteLight(context.Background(), request)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.LightModelInputTooLong || coded.Params["limit"] != "2000" || !errors.Is(err, ports.ErrModelContextTooLong) {
		t.Errorf("over the cap: %v", err)
	}
	if len(setup.model.Requests()) != 1 {
		t.Error("an input over the cap reached the upstream")
	}
}

func TestCompleteLightLimitsTheRatePerIdentity(t *testing.T) {
	setup := withLightModel(2, llmtest.Text("1"), llmtest.Text("2"), llmtest.Text("3"), llmtest.Text("4"))
	alice := gateway.WithIdentity(context.Background(), "alice")
	bob := gateway.WithIdentity(context.Background(), "bob")
	for range 2 {
		if _, err := setup.gateway.CompleteLight(alice, lightRequest("hello")); err != nil {
			t.Fatal(err)
		}
	}
	_, err := setup.gateway.CompleteLight(alice, lightRequest("hello"))
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.LightModelRateLimited || coded.Params["retry_after"] != "30" || !errors.Is(err, ports.ErrModelRateLimited) {
		t.Fatalf("third call: %v", err)
	}
	if _, err := setup.gateway.CompleteLight(bob, lightRequest("hello")); err != nil {
		t.Errorf("another identity: %v", err)
	}
	setup.clock.advance(20 * time.Second)
	_, err = setup.gateway.CompleteLight(alice, lightRequest("hello"))
	if coded, ok := errcode.As(err); !ok || coded.Params["retry_after"] != "10" {
		t.Errorf("20 s later: %v", err)
	}
	setup.clock.advance(10 * time.Second)
	if _, err := setup.gateway.CompleteLight(alice, lightRequest("hello")); err != nil {
		t.Errorf("30 s later: %v", err)
	}
	if got := len(setup.model.Requests()); got != 4 {
		t.Errorf("%d upstream calls, want 4", got)
	}
}

func TestCompleteLightFailuresAndTheLogHoldNoContent(t *testing.T) {
	failure := &ports.ModelError{Provider: ports.KleiaToolkit, Err: errors.Join(ports.ErrModelUnreachable, errors.New("secret detail"))}
	setup := withLightModel(0, llmtest.Text("The secret answer"), llmtest.Fail(failure, true), llmtest.Refuse(errors.New("refused")))
	if _, err := setup.gateway.CompleteLight(context.Background(), lightRequest("The secret prompt")); err != nil {
		t.Fatal(err)
	}
	if _, err := setup.gateway.CompleteLight(context.Background(), lightRequest("The secret prompt")); !errors.Is(err, ports.ErrModelUnreachable) {
		t.Errorf("stream failure: %v", err)
	}
	if _, err := setup.gateway.CompleteLight(context.Background(), lightRequest("The secret prompt")); err == nil {
		t.Error("a refused call answered")
	}
	log := setup.log.String()
	for _, content := range []string{"secret", "Write a title"} {
		if strings.Contains(log, content) {
			t.Errorf("the log holds %q: %s", content, log)
		}
	}
	for _, want := range []string{`"input_tokens":10`, `"code":"model.unreachable"`, `"code":"model.failed"`} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %s: %s", want, log)
		}
	}
}

func TestCompleteLightDropsAnUnclosedReasoningBlock(t *testing.T) {
	setup := withLightModel(0, llmtest.Text("Title<think>cut by the cap"))
	answer, err := setup.gateway.CompleteLight(context.Background(), lightRequest("hello"))
	if err != nil || answer.Text != "Title" {
		t.Errorf("answer %+v, %v", answer, err)
	}
}

func TestCompleteLightEndsWithItsCaller(t *testing.T) {
	setup := withLightModel(0, llmtest.Hang(ports.TextDelta{Text: "partial"}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := setup.gateway.CompleteLight(ctx, lightRequest("hello")); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
