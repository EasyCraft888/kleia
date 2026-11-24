package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// pricedModels offers one model of one provider, the default.
type pricedModels struct {
	llm   ports.LLM
	model session.Model
}

func (m pricedModels) LLM(string, string) (ports.LLM, error) { return m.llm, nil }
func (m pricedModels) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: m.model}}
}
func (pricedModels) Discover(context.Context, session.Model) {}
func (m pricedModels) Default() (session.Model, bool)        { return m.model, true }

type pricingWorld struct {
	settings ports.Settings
	model    session.Model
	usage    ports.Usage
	store    *sqlite.Store
	tracker  *cost.Tracker
}

func initPricing(sc *godog.ScenarioContext) {
	var w *pricingWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &pricingWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.store != nil {
			_ = w.store.Close()
		}
		return ctx, nil
	})
	step(sc, `^the provider "([^"]+)" of kind "([^"]+)" at "([^"]*)" offers "([^"]+)"$`, func(id, kind, url, model string) {
		w.settings.Providers = []ports.ProviderConfig{{ID: id, Kind: kind, BaseURL: url, Models: []string{model}}}
		w.model = session.Model{Provider: id, Model: model}
	})
	step(sc, `^the price grid prices "([^"]+)" of "([^"]+)" at (\d+) per million input and output tokens$`,
		func(model, provider string, price float64) {
			w.settings.Pricing = append(w.settings.Pricing,
				ports.PriceRule{Provider: provider, Model: model, InputPerM: price, OutputPerM: price})
		})
	step(sc, `^a monthly budget in "([^"]+)"$`, func(currency string) {
		w.settings.Budget = &ports.BudgetConfig{MonthlyLimit: 100, Currency: currency}
	})
	step(sc, `^the model answers using (\d+) input and (\d+) output tokens$`, func(in, out int) {
		w.usage = ports.Usage{InputTokens: in, OutputTokens: out}
	})
	step(sc, `^the model answers using (\d+) input tokens, (\d+) of them read from the cache and (\d+) written to it, and (\d+) output tokens$`,
		func(in, read, write, out int) {
			w.usage = ports.Usage{InputTokens: in, OutputTokens: out, CacheReadTokens: read, CacheWriteTokens: write}
		})
	step(sc, `^the model answers using (\d+) input and (\d+) output tokens, the provider reporting a cost of ([\d.]+)$`,
		func(in, out int, reported float64) {
			w.usage = ports.Usage{InputTokens: in, OutputTokens: out, Cost: reported, Reported: true}
		})
	step(sc, `^the user sends a message$`, func() error {
		ctx := context.Background()
		store, err := openStore(ctx, ":memory:")
		if err != nil {
			return err
		}
		w.store = store
		now := time.Now()
		if err := store.Save(ctx, ports.Conversation{ID: "c1", CreatedAt: now, UpdatedAt: now}); err != nil {
			return err
		}
		if w.tracker, err = cost.NewTracker(store, func() ports.Settings { return w.settings }); err != nil {
			return err
		}
		turn := llmtest.Text("Done.")
		turn.Events[len(turn.Events)-1] = ports.Done{Reason: ports.StopEndTurn, Usage: w.usage}
		manager, err := session.New(session.Deps{
			Store: store, Models: pricedModels{llm: llmtest.New(turn), model: w.model}, Usage: w.tracker,
		})
		if err != nil {
			return err
		}
		done, err := manager.Start(ctx, "c1", "Hello")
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
	answer := func() (*ports.MessageUsage, error) {
		c, err := w.store.Load(context.Background(), "c1")
		if err != nil {
			return nil, err
		}
		for _, m := range c.Messages {
			if m.Role == ports.RoleAssistant && m.Usage != nil {
				return m.Usage, nil
			}
		}
		return nil, errors.New("no answer with a usage")
	}
	step(sc, `^the answer costs ([\d.]+)$`, func(want float64) error {
		u, err := answer()
		if err != nil {
			return err
		}
		if !u.Priced || math.Abs(u.Cost-want) > 1e-9 {
			return fmt.Errorf("usage %+v, want a cost of %.4f", *u, want)
		}
		return nil
	})
	step(sc, `^the answer's cost is unknown$`, func() error {
		u, err := answer()
		if err != nil {
			return err
		}
		if u.Priced || u.Cost != 0 {
			return fmt.Errorf("usage %+v, want an unknown cost", *u)
		}
		return nil
	})
	step(sc, `^the month's spending is ([\d.]+)$`, func(want float64) error {
		b, err := w.tracker.Budget(context.Background())
		if err != nil {
			return err
		}
		if b.Unpriced != 0 || math.Abs(b.Spent-want) > 1e-9 {
			return fmt.Errorf("budget %+v, want %.4f spent", b, want)
		}
		return nil
	})
}
