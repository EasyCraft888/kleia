package retry_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/modules/providers/retry"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type rateLimit struct{ after time.Duration }

func (r rateLimit) Error() string                     { return "429" }
func (r rateLimit) RetryAfter() (time.Duration, bool) { return r.after, true }

func run(t *testing.T, llm ports.LLM) []ports.Event {
	t.Helper()
	ch, err := llm.Complete(context.Background(), ports.Request{})
	if err != nil {
		t.Fatal(err)
	}
	var out []ports.Event
	for e := range ch {
		out = append(out, e)
	}
	return out
}

func wrap(inner ports.LLM, delays *[]time.Duration) *retry.LLM {
	return retry.Wrap(inner, retry.Config{BaseDelay: 100 * time.Millisecond, MaxDelay: time.Second, Sleep: func(_ context.Context, d time.Duration) error {
		*delays = append(*delays, d)
		return nil
	}})
}

func TestRetriesTransientFailures(t *testing.T) {
	boom := errors.New("connexion refusée")
	inner := llmtest.New(llmtest.Fail(boom, true), llmtest.Fail(boom, true), llmtest.Text("ok"))
	var delays []time.Duration
	events := run(t, wrap(inner, &delays))
	if len(events) != 2 || events[0] != (ports.TextDelta{Text: "ok"}) {
		t.Fatalf("événements = %#v", events)
	}
	if len(delays) != 2 || delays[1] <= delays[0] {
		t.Errorf("délais non croissants : %v", delays)
	}
	if len(inner.Requests()) != 3 {
		t.Errorf("%d essais", len(inner.Requests()))
	}
}

func TestAttemptsAreBounded(t *testing.T) {
	boom := errors.New("surcharge")
	inner := llmtest.New()
	for range 10 {
		inner.Push(llmtest.Fail(boom, true))
	}
	var delays []time.Duration
	events := run(t, wrap(inner, &delays))
	f, ok := events[0].(ports.Failure)
	if len(events) != 1 || !ok || !errors.Is(f.Err, boom) || !f.Retryable || !strings.Contains(f.Err.Error(), "4 essais") {
		t.Fatalf("événements = %#v", events)
	}
	if n := len(inner.Requests()); n != retry.DefaultMaxAttempts {
		t.Errorf("%d essais, attendu %d", n, retry.DefaultMaxAttempts)
	}
	for _, d := range delays {
		if d > time.Second {
			t.Errorf("délai au-delà du plafond : %s", d)
		}
	}
}

func TestPermanentFailureIsNotRetried(t *testing.T) {
	inner := llmtest.New(llmtest.Fail(errors.New("400"), false), llmtest.Text("jamais"))
	var delays []time.Duration
	if events := run(t, wrap(inner, &delays)); len(events) != 1 || len(delays) != 0 {
		t.Fatalf("événements = %#v, délais = %v", events, delays)
	}
}

func TestStartedResponseIsNotReplayed(t *testing.T) {
	inner := llmtest.New(
		llmtest.Turn{Events: []ports.Event{ports.TextDelta{Text: "Bonj"}, ports.Failure{Err: errors.New("coupure"), Retryable: true}}},
		llmtest.Text("Bonjour"),
	)
	var delays []time.Duration
	events := run(t, wrap(inner, &delays))
	if len(events) != 2 || events[0] != (ports.TextDelta{Text: "Bonj"}) || len(delays) != 0 {
		t.Fatalf("événements = %#v", events)
	}
	if _, ok := events[1].(ports.Failure); !ok {
		t.Errorf("l'échec doit être transmis : %#v", events[1])
	}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	inner := llmtest.New(llmtest.Fail(rateLimit{after: 800 * time.Millisecond}, true), llmtest.Text("ok"))
	var delays []time.Duration
	run(t, wrap(inner, &delays))
	if len(delays) != 1 || delays[0] != 800*time.Millisecond {
		t.Errorf("délais = %v", delays)
	}
}

func TestCancellationStopsRetries(t *testing.T) {
	inner := llmtest.New(llmtest.Fail(errors.New("réseau"), true), llmtest.Text("ok"))
	ctx, cancel := context.WithCancel(context.Background())
	llm := retry.Wrap(inner, retry.Config{BaseDelay: time.Hour})
	ch, _ := llm.Complete(ctx, ports.Request{})
	time.AfterFunc(20*time.Millisecond, cancel)
	for range ch {
	}
	if len(inner.Requests()) != 1 {
		t.Errorf("nouvel essai après annulation")
	}
}
