package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the model failures named by their cause (F1-2), on the providers
// world (provider_steps_test.go).
//
// The real adapter, configured for a provider of the settings, replays an
// error response written by hand from that provider's documentation
// (testdata/errors/*.cassette, checked against real responses in F1-11):
//
//   - Anthropic: https://docs.claude.com/en/api/errors
//   - OpenAI: https://platform.openai.com/docs/guides/error-codes
//   - OpenRouter: https://openrouter.ai/docs/api-reference/errors
//   - LM Studio: https://lmstudio.ai/docs/app/api/endpoints/openai
//   - Ollama: https://github.com/ollama/ollama/blob/main/docs/openai.md
//
// The user's message goes through the agent loop, as in a conversation, and
// the error the loop ends on is sent through the Wails boundary
// (wails.Classify): the code and params are what the interface receives.

// providerTurn is the outcome of the user's message sent through the agent.
type providerTurn struct {
	sent bool
	err  error // what the loop ended on; nil: the turn succeeded
}

var providerOutcome *providerTurn

func initProviderErrors(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		providerOutcome = &providerTurn{}
		return ctx, nil
	})

	step(sc, `^the provider answers the recorded error "([^"]+)"$`, func(file string) error {
		if providers.adapter == "" {
			return errors.New("no adapter configured in the scenario")
		}
		answer, err := providers.recorded(file)
		if err != nil {
			return err
		}
		providers.transport.responses = []replay{answer}
		return nil
	})
	step(sc, `^the provider cannot be reached$`, func() {
		providers.transport.responses = []replay{failingReplay(0)}
	})
	step(sc, `^no key is saved in the keychain$`, func() {
		providers.noKey = true
	})
	step(sc, `^the application log records every level$`, func() {
		logs = &logRecorder{}
		logsPrev = slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	})

	step(sc, `^the user asks the model "([^"]*)"$`, func(ctx context.Context, text string) error {
		return providers.ask(ctx, text)
	})

	step(sc, `^the failure reaches the interface as "([^"]+)"$`, func(want string) error {
		if !providerOutcome.sent {
			return errors.New("no message sent to the model")
		}
		if providerOutcome.err == nil {
			return fmt.Errorf("the turn succeeded, expected the failure %q", want)
		}
		coded := wails.Classify(providerOutcome.err)
		if got := failureText(string(coded.Code), coded.Params); got != want {
			return fmt.Errorf("the interface receives %q, expected %q (error: %w)", got, want, providerOutcome.err)
		}
		return nil
	})
}

// ask sends the user's message through the agent loop over the scenario's
// adapter; the adapter's own events stay readable by the adapter checks
// ("the adapter reports a … failure").
func (w *providerWorld) ask(ctx context.Context, text string) error {
	if err := w.build(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	loop, err := agent.New(&recordingLLM{LLM: w.llm, world: w}, specTools(w.tools), agent.Config{System: w.system})
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	providerOutcome.sent = true
	providerOutcome.err = loop.Send(ctx, &ports.Conversation{ID: "conversation"}, text)
	if ctx.Err() != nil {
		return fmt.Errorf("adapter blocked: %w", ctx.Err())
	}
	return nil
}

// recordingLLM passes the adapter's events to the agent and keeps them in
// the providers world.
type recordingLLM struct {
	ports.LLM
	world *providerWorld
	mu    sync.Mutex
}

func (recording *recordingLLM) Complete(ctx context.Context, request ports.Request) (<-chan ports.Event, error) {
	events, err := recording.LLM.Complete(ctx, request)
	if err != nil {
		return nil, err //nolint:wrapcheck // the adapter's error, as the agent receives it
	}
	relayed := make(chan ports.Event)
	go func() {
		defer close(relayed)
		for event := range events {
			recording.mu.Lock()
			recording.world.events = append(recording.world.events, event)
			recording.mu.Unlock()
			select {
			case relayed <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	return relayed, nil
}

// emptyKeychain holds no key: every reference is missing, as the system
// keychain reports it.
type emptyKeychain struct{}

func (emptyKeychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	return "", fmt.Errorf("secret %q: %w", ref, ports.ErrSecretNotFound)
}
