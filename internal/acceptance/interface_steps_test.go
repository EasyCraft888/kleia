package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// interfaceWorld drives the agent and observes what crosses the Wails
// boundary: the serialized events and the errors of failed calls.
type interfaceWorld struct {
	turns    []llmtest.Turn
	maxTurns int
	events   []wails.AgentEvent
	raw      []string
	coded    *errcode.Error
	cause    string
}

func (w *interfaceWorld) send(text string) error {
	llm := llmtest.New(w.turns...)
	hub := agent.NewHub(func(conv ports.ConversationID, e agent.Event) {
		ev := wails.NewAgentEvent(conv, e)
		b, err := json.Marshal(ev)
		if err != nil {
			panic(err)
		}
		w.events = append(w.events, ev)
		w.raw = append(w.raw, string(b))
	})
	a, err := agent.New(llm, nil, agent.Config{MaxTurns: w.maxTurns}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	_ = a.Send(context.Background(), &ports.Conversation{ID: "c"}, text)
	return nil
}

func (w *interfaceWorld) finishedError() (*wails.ErrorPayload, error) {
	for _, e := range w.events {
		if e.Kind == "finished" {
			if e.Error == nil {
				return nil, errors.New("finished without error")
			}
			return e.Error, nil
		}
	}
	return nil, errors.New("no finished event")
}

func initInterface(sc *godog.ScenarioContext) {
	var w *interfaceWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &interfaceWorld{}
		return ctx, nil
	})
	sc.Step(`^the model asks for "([^"]+)" at every turn, never concluding$`, func(name string) {
		for i := range 50 {
			w.turns = append(w.turns, llmtest.Calls("", llmtest.Call(fmt.Sprint(i), name, `{}`)))
		}
	})
	sc.Step(`^the turn limit is (\d+)$`, func(n int) { w.maxTurns = n })
	sc.Step(`^the model fails with "([^"]+)"$`, func(text string) {
		w.turns = append(w.turns, llmtest.Fail(errors.New(text), false))
	})
	sc.Step(`^the user sends "([^"]*)"$`, func(text string) error { return w.send(text) })
	sc.Step(`^the interface receives the error code "([^"]+)"$`, func(code string) error {
		got, err := w.finishedError()
		if err != nil {
			return err
		}
		if string(got.Code) != code {
			return fmt.Errorf("code %q, want %q", got.Code, code)
		}
		return nil
	})
	sc.Step(`^the error parameter "([^"]+)" is "([^"]*)"$`, func(key, value string) error {
		got, err := w.finishedError()
		if err != nil {
			return err
		}
		if got.Params[key] != value {
			return fmt.Errorf("params %v, want %s=%s", got.Params, key, value)
		}
		return nil
	})
	sc.Step(`^the event sent to the interface does not contain "([^"]+)"$`, func(text string) error {
		for _, raw := range w.raw {
			if strings.Contains(raw, text) {
				return fmt.Errorf("event leaks %q: %s", text, raw)
			}
		}
		return nil
	})
	sc.Step(`^a call fails with the unexpected error "([^"]+)"$`, func(text string) {
		w.coded = wails.Classify(fmt.Errorf("store: %w", errors.New(text)))
		w.cause = string(wails.MarshalError(w.coded))
	})
	sc.Step(`^the call is rejected with the error code "([^"]+)"$`, func(code string) error {
		if string(w.coded.Code) != code {
			return fmt.Errorf("code %q, want %q", w.coded.Code, code)
		}
		return nil
	})
	sc.Step(`^the message sent to the interface does not contain "([^"]+)"$`, func(text string) error {
		if strings.Contains(w.coded.Error(), text) || strings.Contains(w.cause, text) {
			return fmt.Errorf("leak: message %q, cause %s", w.coded.Error(), w.cause)
		}
		return nil
	})
	sc.Step(`^every code of the catalogue has an "([^"]+)" and a "([^"]+)" translation$`, func(first, second string) error {
		locales := []string{first, second}
		dir := filepath.Join("..", "..", "frontend", "src", "shared", "i18n", "locales")
		for _, locale := range locales {
			data, err := os.ReadFile(filepath.Join(dir, locale+".json"))
			if err != nil {
				return err
			}
			var tree map[string]any
			if err := json.Unmarshal(data, &tree); err != nil {
				return err
			}
			for _, code := range errcode.Catalogue() {
				var node any = tree
				for _, part := range strings.Split("errors."+string(code), ".") {
					m, _ := node.(map[string]any)
					node = m[part]
				}
				if s, _ := node.(string); s == "" {
					return fmt.Errorf("%s: no translation for %s", locale, code)
				}
			}
		}
		return nil
	})
}
