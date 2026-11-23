package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/conversation"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type fixedModels struct{ llm ports.LLM }

func (m fixedModels) LLM(string, string) (ports.LLM, error) { return m.llm, nil }
func (fixedModels) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		{Model: session.Model{Provider: "anthropic", Model: "claude-opus-5-5"}},
	}
}
func (fixedModels) Discover(context.Context, session.Model) {}
func (fixedModels) Default() (session.Model, bool) {
	return session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, true
}

type chatWorld struct {
	store    *sqlite.Store
	llm      *llmtest.LLM
	manager  *session.Manager
	streamed strings.Builder
	done     <-chan error
	outcome  error
	refused  error
}

const chatID = ports.ConversationID("c1")

func (w *chatWorld) start() error {
	m, err := session.New(session.Deps{
		Store: w.store, Models: fixedModels{llm: w.llm},
		Sink: func(_ ports.ConversationID, e agent.Event) {
			if t, ok := e.(agent.TextDelta); ok {
				w.streamed.WriteString(t.Text)
			}
		},
	})
	w.manager = m
	return err
}

func (w *chatWorld) send(text string) error {
	if w.manager == nil {
		if err := w.start(); err != nil {
			return err
		}
	}
	done, err := w.manager.Start(context.Background(), chatID, text)
	if err != nil {
		return err
	}
	w.done = done
	return nil
}

func (w *chatWorld) wait() error {
	select {
	case w.outcome = <-w.done:
		return nil
	case <-time.After(2 * time.Second):
		return errors.New("the request did not end")
	}
}

func (w *chatWorld) saved() (ports.Conversation, error) {
	return w.store.Load(context.Background(), chatID)
}

func initChat(sc *godog.ScenarioContext) {
	var w *chatWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &chatWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.manager != nil {
			w.manager.Cancel(chatID)
		}
		if w.store != nil {
			_ = w.store.Close()
		}
		return ctx, nil
	})
	sc.Step(`^a new conversation$`, func() error {
		store, err := sqlite.Open(context.Background(), ":memory:")
		if err != nil {
			return err
		}
		w.store = store
		now := time.Now()
		return store.Save(context.Background(), ports.Conversation{ID: chatID, CreatedAt: now, UpdatedAt: now})
	})
	sc.Step(`^the model answers "([^"]*)"$`, func(text string) { w.llm = llmtest.New(llmtest.Text(text)) })
	sc.Step(`^the model keeps thinking until it is stopped$`, func() {
		w.llm = llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Thinking"}))
	})
	sc.Step(`^I send "([^"]*)" and wait for the answer$`, func(text string) error {
		if err := w.send(text); err != nil {
			return err
		}
		return w.wait()
	})
	sc.Step(`^I send "([^"]*)"$`, func(text string) error {
		if err := w.send(text); err != nil {
			return err
		}
		for deadline := time.Now().Add(time.Second); !w.manager.Running(chatID); {
			if time.Now().After(deadline) {
				return errors.New("the agent did not start")
			}
			time.Sleep(time.Millisecond)
		}
		return nil
	})
	sc.Step(`^I stop the agent$`, func() error {
		if !w.manager.Cancel(chatID) {
			return errors.New("nothing to stop")
		}
		return w.wait()
	})
	sc.Step(`^I send "([^"]*)" while the agent works$`, func(text string) {
		_, w.refused = w.manager.Start(context.Background(), chatID, text)
	})
	sc.Step(`^I switch the conversation to the model "([^"]*)" of "([^"]*)"$`, func(model, provider string) error {
		if err := w.start(); err != nil {
			return err
		}
		return w.manager.SetModel(context.Background(), chatID, session.Model{Provider: provider, Model: model})
	})
	sc.Step(`^the model received a request for "([^"]*)"$`, func(model string) error {
		reqs := w.llm.Requests()
		if len(reqs) == 0 || reqs[0].Model != model {
			return fmt.Errorf("requests %+v", reqs)
		}
		return nil
	})
	sc.Step(`^the conversation is saved with the model "([^"]*)"$`, func(model string) error {
		c, err := w.saved()
		if err != nil {
			return err
		}
		if c.Model != model {
			return fmt.Errorf("model %q", c.Model)
		}
		return nil
	})
	var opened wails.ChatState
	sc.Step(`^the conversation was tainted by external content$`, func() error {
		c, err := w.saved()
		if err != nil {
			return err
		}
		conversation.MarkContaminated(&c)
		return w.store.Save(context.Background(), c)
	})
	sc.Step(`^the interface reopens the conversation$`, func() error {
		w.llm = llmtest.New()
		if err := w.start(); err != nil {
			return err
		}
		var err error
		opened, err = wails.NewChatService(w.manager, w.store, nil, nil, nil).Open(context.Background(), string(chatID))
		return err
	})
	sc.Step(`^the interface shows it as tainted$`, func() error {
		if !opened.Tainted {
			return fmt.Errorf("opened %+v", opened)
		}
		return nil
	})
	sc.Step(`^the conversation is titled "([^"]*)"$`, func(title string) error {
		c, err := w.saved()
		if err != nil {
			return err
		}
		if c.Title != title {
			return fmt.Errorf("title %q", c.Title)
		}
		return nil
	})
	sc.Step(`^the saved conversation has (\d+) messages, the last one reading "([^"]*)"$`, func(n int, text string) error {
		c, err := w.saved()
		if err != nil {
			return err
		}
		if len(c.Messages) != n || conversation.Text(c.Messages[n-1]) != text {
			return fmt.Errorf("%d messages: %+v", len(c.Messages), c.Messages)
		}
		return nil
	})
	sc.Step(`^the text "([^"]*)" was streamed to the interface$`, func(text string) error {
		if w.streamed.String() != text {
			return fmt.Errorf("streamed %q", w.streamed.String())
		}
		return nil
	})
	sc.Step(`^the request ends with the error code "([^"]*)"$`, func(code string) error {
		if got := wails.Classify(w.outcome); got == nil || string(got.Code) != code {
			return fmt.Errorf("outcome %w", w.outcome)
		}
		return nil
	})
	sc.Step(`^the saved conversation keeps the message "([^"]*)"$`, func(text string) error {
		c, err := w.saved()
		if err != nil {
			return err
		}
		if len(c.Messages) == 0 || conversation.Text(c.Messages[0]) != text {
			return fmt.Errorf("messages %+v", c.Messages)
		}
		return nil
	})
	sc.Step(`^the second message is refused with the error code "([^"]*)"$`, func(code string) error {
		if got := wails.Classify(w.refused); got == nil || string(got.Code) != code {
			return fmt.Errorf("refusal %w", w.refused)
		}
		return nil
	})
}

// Acquire and Release: these doubles hold nothing.
func (fixedModels) Acquire(context.Context, ports.ConversationID, string) error { return nil }
func (fixedModels) Release(context.Context, ports.ConversationID, string) error { return nil }
