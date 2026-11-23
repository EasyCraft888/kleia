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
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// interfaceWorld drives the agent and observes what crosses the Wails
// boundary: the serialized events and the errors of failed calls.
type interfaceWorld struct {
	tools    *registry.Registry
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
	var tools agent.Tools
	if w.tools != nil {
		tools = w.tools
	}
	a, err := agent.New(llm, tools, agent.Config{MaxTurns: w.maxTurns}, agent.WithHub(hub))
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

func (w *interfaceWorld) register(h *commandtest.Handler) error {
	if w.tools == nil {
		w.tools = registry.New()
	}
	core, err := command.NewCore(command.Deps{
		Policy:   mustPolicy(commandtest.Rules("*", "auto")),
		Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	cmd, err := core.Wrap(h)
	if err != nil {
		return err
	}
	return w.tools.Register(cmd)
}

func mustPolicy(rules []ports.PermissionRule) *policy.Policy {
	p, err := policy.New(rules)
	if err != nil {
		panic(err)
	}
	return p
}

func (w *interfaceWorld) finishedCall() (*wails.ToolCallEvent, error) {
	for _, e := range w.events {
		if e.Kind == "tool_call_finished" && e.ToolCall != nil {
			return e.ToolCall, nil
		}
	}
	return nil, errors.New("no tool_call_finished event")
}

func initInterface(sc *godog.ScenarioContext) {
	var w *interfaceWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &interfaceWorld{}
		return ctx, nil
	})
	step(sc, `^the model asks for "([^"]+)" at every turn, never concluding$`, func(name string) {
		for i := range 50 {
			w.turns = append(w.turns, llmtest.Calls("", llmtest.Call(fmt.Sprint(i), name, `{}`)))
		}
	})
	step(sc, `^the tool "([^"]+)" fails with "([^"]+)"$`, func(name, text string) error {
		h := commandtest.NewHandler(name)
		h.Fn = func(context.Context, json.RawMessage) (command.Output, error) {
			return command.Output{}, errors.New(text)
		}
		return w.register(h)
	})
	step(sc, `^the tool "([^"]+)" returns "([^"]+)"$`, func(name, text string) error {
		h := commandtest.NewHandler(name)
		h.Text = text
		return w.register(h)
	})
	step(sc, `^the model calls "([^"]+)" then answers "([^"]+)"$`, func(name, text string) {
		w.turns = append(w.turns, llmtest.Calls("", llmtest.Call("t1", name, `{}`)), llmtest.Text(text))
	})
	step(sc, `^the tool block receives the error code "([^"]+)"$`, func(code string) error {
		call, err := w.finishedCall()
		if err != nil {
			return err
		}
		if call.Error == nil || string(call.Error.Code) != code || call.Result != "" {
			return fmt.Errorf("tool call %+v", call)
		}
		return nil
	})
	step(sc, `^the tool block receives the result "([^"]+)" in 0 ms or more$`, func(text string) error {
		call, err := w.finishedCall()
		if err != nil {
			return err
		}
		if call.Result != text || call.Error != nil || call.Status != "success" || call.DurationMs < 0 {
			return fmt.Errorf("tool call %+v", call)
		}
		return nil
	})
	step(sc, `^the turn limit is (\d+)$`, func(n int) { w.maxTurns = n })
	step(sc, `^the model fails with "([^"]+)"$`, func(text string) {
		w.turns = append(w.turns, llmtest.Fail(errors.New(text), false))
	})
	step(sc, `^the user sends "([^"]*)"$`, func(text string) error { return w.send(text) })
	step(sc, `^the interface receives the error code "([^"]+)"$`, func(code string) error {
		got, err := w.finishedError()
		if err != nil {
			return err
		}
		if string(got.Code) != code {
			return fmt.Errorf("code %q, want %q", got.Code, code)
		}
		return nil
	})
	step(sc, `^the error parameter "([^"]+)" is "([^"]*)"$`, func(key, value string) error {
		got, err := w.finishedError()
		if err != nil {
			return err
		}
		if got.Params[key] != value {
			return fmt.Errorf("params %v, want %s=%s", got.Params, key, value)
		}
		return nil
	})
	step(sc, `^the event sent to the interface does not contain "([^"]+)"$`, func(text string) error {
		for _, raw := range w.raw {
			if strings.Contains(raw, text) {
				return fmt.Errorf("event leaks %q: %s", text, raw)
			}
		}
		return nil
	})
	step(sc, `^a call fails with the unexpected error "([^"]+)"$`, func(text string) {
		w.coded = wails.Classify(fmt.Errorf("store: %w", errors.New(text)))
		w.cause = string(wails.MarshalError(w.coded))
	})
	step(sc, `^the call is rejected with the error code "([^"]+)"$`, func(code string) error {
		if string(w.coded.Code) != code {
			return fmt.Errorf("code %q, want %q", w.coded.Code, code)
		}
		return nil
	})
	step(sc, `^the message sent to the interface does not contain "([^"]+)"$`, func(text string) error {
		if strings.Contains(w.coded.Error(), text) || strings.Contains(w.cause, text) {
			return fmt.Errorf("leak: message %q, cause %s", w.coded.Error(), w.cause)
		}
		return nil
	})
	step(sc, `^every code of the catalogue has an "([^"]+)" and a "([^"]+)" translation$`, func(first, second string) error {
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
