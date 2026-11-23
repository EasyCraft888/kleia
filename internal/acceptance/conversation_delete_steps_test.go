package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of deleting a conversation and reusing an empty one: the conversation
// service the frontend calls, over the history of the History switch steps
// (hw), with the remover the composition root gives it: stop the running
// reply, then delete.

type convDeleteWorld struct {
	events  []string
	err     error
	done    <-chan error         // the reply still being written
	replyTo ports.ConversationID // its conversation
}

var cdw *convDeleteWorld

func (w *convDeleteWorld) service() *wails.ConversationService {
	svc := wails.NewConversationServiceWithOpener(hw.hist, func(e string) { w.events = append(w.events, e) }, hw.hist.Open)
	return wails.WithRemover(svc, func(ctx context.Context, id ports.ConversationID) error {
		if hw.manager != nil {
			if err := hw.manager.Stop(ctx, id); err != nil {
				return err
			}
		}
		_, err := hw.hist.Delete(ctx, id)
		return err
	})
}

func initConversationDelete(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		cdw = &convDeleteWorld{}
		return ctx, nil
	})

	step(sc, `^a reply to "([^"]*)" is still being written$`, func(ctx context.Context, text string) error {
		m, err := session.New(session.Deps{Store: hw.hist, Models: fixedModels{llm: llmtest.New(llmtest.Hang(ports.TextDelta{Text: "Drafting"}))}})
		if err != nil {
			return err
		}
		hw.manager = m
		id := hw.hist.Current()
		cdw.replyTo = id
		if cdw.done, err = m.Start(ctx, id, text); err != nil {
			return err
		}
		for deadline := time.Now().Add(time.Second); !m.Running(id); {
			if time.Now().After(deadline) {
				return fmt.Errorf("the reply to %q did not start", text)
			}
			time.Sleep(time.Millisecond)
		}
		return nil
	})
	step(sc, `^the user deletes the current conversation$`, func(ctx context.Context) error {
		return cdw.service().Delete(ctx, string(hw.hist.Current()))
	})
	step(sc, `^the user deletes the conversation "([^"]*)" from the list$`, func(ctx context.Context, id string) error {
		cdw.err = cdw.service().Delete(ctx, id)
		return nil
	})
	step(sc, `^the deletion is refused with the code "([^"]*)"$`, func(code string) error {
		if coded, ok := errcode.As(cdw.err); !ok || string(coded.Code) != code {
			return fmt.Errorf("error %w, want %s", cdw.err, code)
		}
		return nil
	})
	step(sc, `^the frontend was told that the conversation list changed$`, func() error {
		if !slices.Contains(cdw.events, wails.ConversationsChangedEvent) {
			return fmt.Errorf("events %q", cdw.events)
		}
		return nil
	})
	step(sc, `^the reply is no longer being written$`, func() error {
		select {
		case <-cdw.done: //nolint:errcheck // the reply's outcome is its cancellation
		case <-time.After(time.Second):
			return errors.New("the reply did not end")
		}
		if hw.manager.Running(cdw.replyTo) {
			return fmt.Errorf("still running")
		}
		return nil
	})
	step(sc, `^the user opens a new conversation again$`, func(ctx context.Context) error {
		hw.previous = hw.hist.Current()
		_, err := cdw.service().Create(ctx)
		return err
	})
	step(sc, `^the current conversation is the same one$`, func() error {
		if cur := hw.hist.Current(); cur == "" || cur != hw.previous {
			return fmt.Errorf("current conversation %q, expected %q", cur, hw.previous)
		}
		return nil
	})
	step(sc, `^the history holds (\d+) conversations?$`, func(ctx context.Context, n int) error {
		list, err := hw.hist.List(ctx)
		if err != nil || len(list) != n {
			return fmt.Errorf("%d conversations (err %w), expected %d", len(list), err, n)
		}
		return nil
	})
}
