// Package retry wraps an LLM port to retry transient failures (network, rate
// limit, overload) with an increasing delay and a bounded number of
// attempts.
//
// Only a failure that occurs before any content is retried: a response that
// has already started is never replayed, so the displayed text is not
// duplicated.
package retry

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Defaults.
const (
	DefaultMaxAttempts = 4
	DefaultBaseDelay   = time.Second
	DefaultMaxDelay    = 30 * time.Second
)

// Hinted is implemented by the errors that carry the delay requested by the
// provider (Retry-After header).
type Hinted interface {
	RetryAfter() (time.Duration, bool)
}

// Config tunes the retries.
type Config struct {
	MaxAttempts int           // attempts in total, first included; zero: DefaultMaxAttempts
	BaseDelay   time.Duration // delay before the 2nd attempt, doubled afterwards; zero: DefaultBaseDelay
	MaxDelay    time.Duration // cap; zero: DefaultMaxDelay
	// Sleep waits for d or cancellation; replaceable in tests.
	Sleep func(ctx context.Context, d time.Duration) error
}

// LLM is an LLM port with retries.
type LLM struct {
	inner ports.LLM
	cfg   Config
}

// Wrap wraps an LLM port.
func Wrap(inner ports.LLM, cfg Config) *LLM {
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultMaxAttempts
	}
	if cfg.BaseDelay <= 0 {
		cfg.BaseDelay = DefaultBaseDelay
	}
	if cfg.MaxDelay <= 0 {
		cfg.MaxDelay = DefaultMaxDelay
	}
	if cfg.Sleep == nil {
		cfg.Sleep = sleep
	}
	return &LLM{inner: inner, cfg: cfg}
}

// Capabilities implements ports.LLM.
func (l *LLM) Capabilities() ports.Capabilities {
	return l.inner.Capabilities()
}

// Delay returns the delay before attempt n+1 (n ≥ 1): base delay doubled at
// each attempt, with a random share, capped.
func (l *LLM) Delay(n int) time.Duration {
	d := l.cfg.BaseDelay << (n - 1)
	if d <= 0 || d > l.cfg.MaxDelay {
		d = l.cfg.MaxDelay
	}
	// Between 75% and 100% of the delay, to spread out the retries.
	return d - time.Duration(rand.Int64N(int64(d)/4+1)) //nolint:gosec // simply spreads out the retries, no security concern
}

// Complete implements ports.LLM.
func (l *LLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	first, err := l.inner.Complete(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("retry: %w", err)
	}
	out := make(chan ports.Event)
	go func() {
		defer close(out)
		events := first
		for attempt := 1; ; attempt++ {
			failure, started, ok := forward(ctx, events, out)
			if !ok || failure == nil {
				return
			}
			if started || !failure.Retryable || attempt >= l.cfg.MaxAttempts {
				if attempt > 1 {
					failure.Err = fmt.Errorf("after %d attempts: %w", attempt, failure.Err)
				}
				send(ctx, out, *failure)
				return
			}
			delay := l.Delay(attempt)
			var ra Hinted
			if errors.As(failure.Err, &ra) {
				if d, ok := ra.RetryAfter(); ok && d > delay {
					delay = min(d, l.cfg.MaxDelay)
				}
			}
			if l.cfg.Sleep(ctx, delay) != nil {
				return
			}
			next, err := l.inner.Complete(ctx, req)
			if err != nil {
				send(ctx, out, ports.Failure{Err: fmt.Errorf("retry: %w", err)})
				return
			}
			events = next
		}
	}()
	return out, nil
}

// forward relays the events until the end of the stream. A Failure is not
// relayed: it is returned, with the indication of whether content has already
// been emitted. ok is false if the context is cancelled.
func forward(ctx context.Context, in <-chan ports.Event, out chan<- ports.Event) (failure *ports.Failure, started, ok bool) {
	for e := range in {
		if f, isFailure := e.(ports.Failure); isFailure {
			failure = &f
			continue
		}
		if _, isDone := e.(ports.Done); !isDone {
			started = true
		}
		if !send(ctx, out, e) {
			return nil, started, false
		}
	}
	return failure, started, ctx.Err() == nil
}

func send(ctx context.Context, out chan<- ports.Event, e ports.Event) bool {
	select {
	case out <- e:
		return true
	case <-ctx.Done():
		return false
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("retry: %w", ctx.Err())
	}
}
