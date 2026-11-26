package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

type askWorld struct {
	questions *wails.QuestionService
	llm       *llmtest.LLM
	conv      ports.Conversation
	cancel    context.CancelFunc
	done      chan error
	finished  []agent.ToolCallFinished
	refused   error
	outcome   error // result of the agent run
	ended     bool
}

func (w *askWorld) start(text string) error {
	core, err := command.NewCore(command.Deps{
		Policy:   mustPolicy(nil),
		Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	p, err := policy.WithDefaults(nil, ports.PermissionRule{Pattern: askuser.Name, Level: ports.LevelAuto})
	if err != nil {
		return err
	}
	core.SetPolicy(p)
	cmd, err := core.Wrap(askuser.New(w.questions))
	if err != nil {
		return err
	}
	tools := registry.New()
	if err := tools.Register(cmd); err != nil {
		return err
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(w.llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel, w.done, w.conv = cancel, make(chan error, 1), ports.Conversation{ID: "c1"}
	go func() { w.done <- a.Send(ctx, &w.conv, text) }()
	return nil
}

func (w *askWorld) wait() error {
	if w.ended {
		return nil
	}
	select {
	case w.outcome = <-w.done:
		w.ended = true
		return nil
	case <-time.After(settleLimit):
		return errors.New("the agent did not finish")
	}
}

func (w *askWorld) pending() ([]wails.QuestionView, error) {
	for deadline := time.Now().Add(settleLimit); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if p := w.questions.Pending("c1"); len(p) > 0 {
			return p, nil
		}
	}
	return nil, errors.New("no pending question")
}

func initAskUser(sc *godog.ScenarioContext) {
	var w *askWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &askWorld{questions: wails.NewQuestionService(nil)}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.cancel != nil {
			w.cancel()
		}
		return ctx, nil
	})
	var asked map[string]any
	call := func() {
		args, _ := json.Marshal(asked)
		w.llm = llmtest.New(llmtest.Calls("", llmtest.Call("t1", askuser.Name, string(args))), llmtest.Text("Done."))
	}
	ask := func(message, schema string) {
		asked = map[string]any{"message": message, "schema": json.RawMessage(schema)}
		call()
	}
	step(sc, `^the model asks the user "([^"]+)" with a required choice "([^"]+)" among "([^"]+)" and "([^"]+)"$`,
		func(message, field, a, b string) {
			ask(message, fmt.Sprintf(`{"type":"object","required":[%q],"properties":{%q:{"type":"string","enum":[%q,%q]}}}`, field, field, a, b))
		})
	step(sc, `^the model asks the user "([^"]+)" with a secret field "([^"]+)"$`, func(message, field string) {
		ask(message, fmt.Sprintf(`{"type":"object","properties":{%q:{"type":"string","format":"password"}}}`, field))
	})
	step(sc, `^the model asks the user "([^"]+)" with the schema:$`, func(message string, schema *godog.DocString) {
		ask(message, schema.Content)
	})
	step(sc, `^the model gives the presentation hints:$`, func(ui *godog.DocString) {
		asked["ui"] = json.RawMessage(ui.Content)
		call()
	})
	step(sc, `^the pending question carries the widget "([^"]+)" for "([^"]+)"$`, func(widget, field string) error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		var ui struct {
			Fields map[string]struct {
				Widget string `json:"widget"`
			} `json:"fields"`
		}
		if err := json.Unmarshal(p[0].UI, &ui); err != nil || ui.Fields[field].Widget != widget {
			return fmt.Errorf("ui %s", p[0].UI)
		}
		return nil
	})
	step(sc, `^the user asks the assistant "([^"]+)"$`, func(text string) error { return w.start(text) })
	step(sc, `^the question is pending in the interface$`, func() error {
		_, err := w.pending()
		return err
	})
	step(sc, `^the user answers (\{.*\})$`, func(content string) error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		if err := w.questions.Answer(p[0].ID, "accept", json.RawMessage(content)); err != nil {
			return err
		}
		return w.wait()
	})
	step(sc, `^the user declines the question$`, func() error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		if err := w.questions.Answer(p[0].ID, "decline", nil); err != nil {
			return err
		}
		return w.wait()
	})
	step(sc, `^the model receives the tool result (\{.*\})$`, func(want string) error {
		reqs := w.llm.Requests()
		if len(reqs) < 2 {
			return fmt.Errorf("%d requests", len(reqs))
		}
		last := reqs[len(reqs)-1].Messages
		for _, m := range last {
			for _, part := range m.Parts {
				if r, ok := part.(ports.ToolResultPart); ok && r.CallID == "t1" {
					if r.Content != want || r.IsError {
						return fmt.Errorf("result %+v", r)
					}
					return nil
				}
			}
		}
		return errors.New("no tool result")
	})
	step(sc, `^the model is told the schema is refused, naming "([^"]+)"$`, func(want string) error {
		if err := w.wait(); err != nil {
			return err
		}
		reqs := w.llm.Requests()
		for _, m := range reqs[len(reqs)-1].Messages {
			for _, part := range m.Parts {
				if r, ok := part.(ports.ToolResultPart); ok && r.CallID == "t1" {
					if !r.IsError || !strings.Contains(r.Content, want) {
						return fmt.Errorf("result %+v", r)
					}
					return nil
				}
			}
		}
		return errors.New("no tool result")
	})
	step(sc, `^the conversation is not tainted$`, func() error {
		if w.conv.Contaminated {
			return errors.New("tainted")
		}
		return nil
	})
	step(sc, `^the answer (\{.*\}) is refused with the error code "([^"]+)"$`, func(content, code string) error {
		p, err := w.pending()
		if err != nil {
			return err
		}
		w.refused = w.questions.Answer(p[0].ID, "accept", json.RawMessage(content))
		if c, ok := errcode.As(w.refused); !ok || string(c.Code) != code || len(c.Fields) == 0 {
			return fmt.Errorf("refusal %w", w.refused)
		}
		return nil
	})
	step(sc, `^the question is still pending$`, func() error {
		_, err := w.pending()
		return err
	})
	step(sc, `^the user stops the agent$`, func() error {
		w.cancel()
		return w.wait()
	})
	// The question is withdrawn as the agent stops, possibly just after it
	// reports the end of its run.
	step(sc, `^no question is pending any more$`, func() error {
		deadline := time.Now().Add(settleLimit)
		for p := w.questions.Pending("c1"); len(p) != 0; p = w.questions.Pending("c1") {
			if time.Now().After(deadline) {
				return fmt.Errorf("pending %+v", p)
			}
			time.Sleep(time.Millisecond)
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" ends "([^"]+)" without any question shown$`, func(name, status string) error {
		if err := w.wait(); err != nil {
			return err
		}
		for _, f := range w.finished {
			if f.Name == name {
				if string(f.Status) != status {
					return fmt.Errorf("status %s", f.Status)
				}
				return nil
			}
		}
		return errors.New("tool not called")
	})
}
