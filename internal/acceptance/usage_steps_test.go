package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

type usageWorld struct {
	settings ports.Settings
	store    *sqlite.Store
	tracker  *cost.Tracker
	manager  *session.Manager
	llm      *llmtest.LLM
	opened   wails.ChatState
}

func spent(in, out int) llmtest.Turn {
	t := llmtest.Text("Four tasks.")
	t.Events[len(t.Events)-1] = ports.Done{Reason: ports.StopEndTurn, Usage: ports.Usage{InputTokens: in, OutputTokens: out}}
	return t
}

func initUsage(sc *godog.ScenarioContext) {
	var w *usageWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &usageWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.store != nil {
			_ = w.store.Close()
		}
		return ctx, nil
	})
	step(sc, `^the remote model "([^"]+)" priced at (\d+) per million input tokens and (\d+) per million output tokens$`,
		func(model string, in, out int) {
			w.settings = ports.Settings{
				Providers: []ports.ProviderConfig{{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic", Models: []string{model}}},
				Pricing:   []ports.PriceRule{{Provider: "anthropic", Model: model, InputPerM: float64(in), OutputPerM: float64(out)}},
			}
		})
	step(sc, `^the model calls a tool then answers, each call using (\d+) input and (\d+) output tokens$`, func(in, out int) {
		call := llmtest.Calls("", llmtest.Call("1", "tasks.list", `{}`))
		call.Events[len(call.Events)-1] = ports.Done{Reason: ports.StopToolUse, Usage: ports.Usage{InputTokens: in, OutputTokens: out}}
		w.llm = llmtest.New(call, spent(in, out))
	})
	step(sc, `^the user sends "([^"]+)" in a new conversation$`, func(text string) error {
		store, err := openStore(context.Background(), ":memory:")
		if err != nil {
			return err
		}
		w.store = store
		now := time.Now()
		if err := store.Save(context.Background(), ports.Conversation{ID: "c1", CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		w.tracker, err = cost.NewTracker(store, func() ports.Settings { return w.settings })
		if err != nil {
			return err
		}
		w.manager, err = session.New(session.Deps{Store: store, Models: fixedModels{llm: w.llm}, Usage: w.tracker})
		if err != nil {
			return err
		}
		done, err := w.manager.Start(context.Background(), "c1", text)
		if err != nil {
			return err
		}
		select {
		case err := <-done:
			return err
		case <-time.After(2 * time.Second):
			return errors.New("the request did not end")
		}
	})
	step(sc, `^the price grid changes to (\d+) per million input tokens$`, func(in int) {
		w.settings.Pricing[0].InputPerM = float64(in)
	})
	step(sc, `^the conversation is reopened$`, func() error {
		var err error
		w.opened, err = wails.NewChatService(w.manager, w.store, nil, nil, nil).Open(context.Background(), "c1")
		return err
	})
	step(sc, `^the answer has (\d+) calls of (\d+) → (\d+) tokens costing ([\d.]+) each$`, func(n, in, out int, each float64) error {
		for _, m := range w.opened.Messages {
			if m.Role != "assistant" {
				continue
			}
			if len(m.Usage) != n {
				return fmt.Errorf("usage %+v", m.Usage)
			}
			for _, u := range m.Usage {
				if u.InputTokens != in || u.OutputTokens != out || math.Abs(u.Cost-each) > 1e-9 || !u.Priced {
					return fmt.Errorf("call %+v", u)
				}
			}
			return nil
		}
		return errors.New("no answer")
	})
	step(sc, `^the costs of the messages add up to the total shown in the conversation header$`, func() error {
		c, err := w.store.Load(context.Background(), "c1")
		if err != nil {
			return err
		}
		var sum float64
		var tokens int
		for _, m := range c.Messages {
			if m.Usage != nil {
				sum += m.Usage.Cost
				tokens += m.Usage.InputTokens + m.Usage.OutputTokens
			}
		}
		total, err := wails.NewModelService(w.manager, fixedModels{}, w.tracker, func() ports.Settings { return w.settings }).
			Usage(context.Background(), "c1")
		if err != nil {
			return err
		}
		if math.Abs(total.Cost-sum) > 1e-9 || total.Tokens != tokens || sum == 0 {
			return fmt.Errorf("messages %.6f / %d tokens, header %.6f / %d", sum, tokens, total.Cost, total.Tokens)
		}
		return nil
	})
}
