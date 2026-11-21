// Package retry enveloppe un port LLM pour réessayer les échecs passagers
// (réseau, limite de débit, surcharge) avec un délai croissant et un nombre
// d'essais borné.
//
// Seul un échec survenu avant tout contenu est réessayé : une réponse déjà
// commencée n'est jamais rejouée, pour ne pas dupliquer le texte affiché.
package retry

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Valeurs par défaut.
const (
	DefaultMaxAttempts = 4
	DefaultBaseDelay   = time.Second
	DefaultMaxDelay    = 30 * time.Second
)

// Hinted est implémentée par les erreurs qui portent le délai demandé par le
// fournisseur (en-tête Retry-After).
type Hinted interface {
	RetryAfter() (time.Duration, bool)
}

// Config règle les reprises.
type Config struct {
	MaxAttempts int           // essais au total, premier compris ; zéro : DefaultMaxAttempts
	BaseDelay   time.Duration // délai avant le 2e essai, doublé ensuite ; zéro : DefaultBaseDelay
	MaxDelay    time.Duration // plafond ; zéro : DefaultMaxDelay
	// Sleep attend d ou l'annulation ; remplaçable dans les tests.
	Sleep func(ctx context.Context, d time.Duration) error
}

// LLM est un port LLM avec reprises.
type LLM struct {
	inner ports.LLM
	cfg   Config
}

// Wrap enveloppe un port LLM.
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

// Capabilities implémente ports.LLM.
func (l *LLM) Capabilities() ports.Capabilities {
	return l.inner.Capabilities()
}

// Delay renvoie le délai avant l'essai n+1 (n ≥ 1) : délai de base doublé à
// chaque essai, avec une part aléatoire, plafonné.
func (l *LLM) Delay(n int) time.Duration {
	d := l.cfg.BaseDelay << (n - 1)
	if d <= 0 || d > l.cfg.MaxDelay {
		d = l.cfg.MaxDelay
	}
	// Entre 75 % et 100 % du délai, pour étaler les reprises.
	return d - time.Duration(rand.Int64N(int64(d)/4+1)) //nolint:gosec // simple étalement des reprises, sans enjeu de sécurité
}

// Complete implémente ports.LLM.
func (l *LLM) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	first, err := l.inner.Complete(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("retry : %w", err)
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
					failure.Err = fmt.Errorf("après %d essais : %w", attempt, failure.Err)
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
				send(ctx, out, ports.Failure{Err: fmt.Errorf("retry : %w", err)})
				return
			}
			events = next
		}
	}()
	return out, nil
}

// forward transmet les événements jusqu'à la fin du flux. Un Failure n'est pas
// transmis : il est renvoyé, avec l'indication qu'un contenu a déjà été émis.
// ok est faux si le contexte est annulé.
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
		return fmt.Errorf("retry : %w", ctx.Err())
	}
}
