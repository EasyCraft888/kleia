package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/history"
	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the incognito costs (E15-5, ADR 0036): a turn is driven through
// session.Manager over the history switch, with the real cost.Tracker over a
// real SQLite ledger; the costs screen is read through wails.CostService, as
// its JSON reaches the frontend.

// incScreenJSON is the part of the costs screen these scenarios read. The
// "incognito" flag of a conversation line is the wire contract of E15-5.
type incScreenJSON struct {
	Tokens int     `json:"tokens"`
	Cost   float64 `json:"cost"`
	Days   []struct {
		Day  string  `json:"day"`
		Cost float64 `json:"cost"`
	} `json:"days"`
	Providers []struct {
		Provider string  `json:"provider"`
		Tokens   int     `json:"tokens"`
		Cost     float64 `json:"cost"`
	} `json:"providers"`
	Conversations []incLineJSON `json:"conversations"`
}

type incLineJSON struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Deleted   bool    `json:"deleted"`
	Incognito bool    `json:"incognito"`
	Tokens    int     `json:"tokens"`
	Cost      float64 `json:"cost"`
	Models    []struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	} `json:"models"`
}

type incCostWorld struct {
	now      time.Time
	settings ports.Settings
	store    *sqlite.Store
	hist     *history.History
	tracker  *cost.Tracker
	manager  *session.Manager
	llm      *llmtest.LLM
	notes    []ports.Notification
	screen   incScreenJSON
}

func (w *incCostWorld) Notify(_ context.Context, n ports.Notification) error {
	w.notes = append(w.notes, n)
	return nil
}

func (w *incCostWorld) current() ports.Settings { return w.settings }

// send runs one turn of the current conversation (a new one when there is
// none yet) that uses the given tokens.
func (w *incCostWorld) send(ctx context.Context, in, out int) error {
	if w.hist.Current() == "" {
		if _, err := w.hist.Open(ctx); err != nil {
			return err
		}
	}
	if w.manager == nil {
		m, err := session.New(session.Deps{Store: w.hist, Models: fixedModels{llm: w.llm}, Usage: w.tracker})
		if err != nil {
			return err
		}
		w.manager = m
	}
	w.llm.Push(spent(in, out))
	done, err := w.manager.Start(ctx, w.hist.Current(), "Hello")
	if err != nil {
		return fmt.Errorf("sending: %w", err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		return errors.New("the request did not end")
	}
}

// delegate runs one message of the current conversation in which the
// assistant delegates to a sub-agent on the model then waits for it (E37-2,
// E37-3): the assistant's own calls use no tokens, the sub-agent's answer
// uses the given ones. The sub-agent tools go through the security core of
// the shared world, with the tracker as their usage. The assistant's
// requests (no system prompt) and the sub-agent's are scripted apart: they
// run side by side.
func (w *incCostWorld) delegate(ctx context.Context, provider, model string, in, out int) error {
	if w.hist.Current() == "" {
		if _, err := w.hist.Open(ctx); err != nil {
			return err
		}
	}
	if w.manager != nil {
		return errors.New("a delegation is the conversation's first message in these scenarios")
	}
	sub := llmtest.New()
	models := fixedModels{llm: parentOrSub{parent: w.llm, sub: sub}}
	tools, err := delegationTools(models, w.tracker)
	if err != nil {
		return err
	}
	if w.manager, err = session.New(session.Deps{Store: w.hist, Models: models, Usage: w.tracker, Tools: tools}); err != nil {
		return err
	}
	args := fmt.Sprintf(`{"name": "research", "task": "Summarise my notes", "tools": [], "model": %q}`, provider+"/"+model)
	asks := llmtest.Calls("", llmtest.Call("delegate-1", delegateTool, args))
	waits := llmtest.Calls("", llmtest.Call("wait-1", "core.subagent_wait", `{}`))
	answers := llmtest.Text("Done.")
	asks.Events[len(asks.Events)-1] = ports.Done{Reason: ports.StopToolUse}
	waits.Events[len(waits.Events)-1] = ports.Done{Reason: ports.StopToolUse}
	answers.Events[len(answers.Events)-1] = ports.Done{Reason: ports.StopEndTurn}
	w.llm.Push(asks, waits, answers)
	sub.Push(spent(in, out))
	done, err := w.manager.Start(ctx, w.hist.Current(), "Summarise my notes")
	if err != nil {
		return fmt.Errorf("sending: %w", err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(waitTimeout):
		return errors.New("the request did not end")
	}
}

// parentOrSub serves the assistant's requests (no system prompt) from one
// script and the sub-agent's from another.
type parentOrSub struct{ parent, sub *llmtest.LLM }

func (l parentOrSub) Capabilities() ports.Capabilities { return l.parent.Capabilities() }

func (l parentOrSub) Complete(ctx context.Context, req ports.Request) (<-chan ports.Event, error) {
	if req.System == "" {
		return l.parent.Complete(ctx, req) //nolint:wrapcheck // the fake's own errors
	}
	return l.sub.Complete(ctx, req) //nolint:wrapcheck // the fake's own errors
}

// delegationTools are the sub-agent tools alone, behind the security core
// of the shared world.
func delegationTools(models session.Models, usage session.Usage) (agent.Tools, error) {
	p, err := policy.WithDefaults(world.rules, delegateDefaults()...)
	if err != nil {
		return nil, fmt.Errorf("policy: %w", err)
	}
	core, err := command.NewCore(command.Deps{Policy: p, Approver: world.approver, Journal: world.journal, Timeout: testTimeout})
	if err != nil {
		return nil, fmt.Errorf("core: %w", err)
	}
	reg := registry.New()
	handlers, err := subagentTools(reg, models, usage, func(ports.ConversationID, agent.Event) {}, func() int { return defaultSubAgentsAtOnce })
	if err != nil {
		return nil, err
	}
	for _, h := range handlers {
		cmd, err := core.Wrap(h)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", h.Spec().Name, err)
		}
		if err := reg.Register(cmd); err != nil {
			return nil, err //nolint:wrapcheck // the registry's own errors
		}
	}
	return reg, nil
}

func (w *incCostWorld) open(ctx context.Context) error {
	out, err := wails.NewCostService(w.tracker, w.hist, w.current).Summary(ctx, "")
	if err != nil {
		return fmt.Errorf("costs screen: %w", err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &w.screen)
}

func (w *incCostWorld) line(kind string) (incLineJSON, bool) {
	for _, l := range w.screen.Conversations {
		if (kind == "incognito") == l.Incognito && (kind == "incognito" || l.Title == kind) {
			return l, true
		}
	}
	return incLineJSON{}, false
}

// ledgerRow is the only usage row of the ledger.
func (w *incCostWorld) ledgerRow(ctx context.Context) (ports.UsageTotal, error) {
	rows, err := w.store.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupConversationModel})
	if err != nil {
		return ports.UsageTotal{}, err
	}
	if len(rows) != 1 {
		return ports.UsageTotal{}, fmt.Errorf("the ledger holds %d usage rows %+v, expected 1", len(rows), rows)
	}
	return rows[0], nil
}

var incSwitches = map[string]ports.IncognitoSettings{
	"all the switches in effect":       {AuditLog: true, History: true, Logs: true},
	"the History switch not in effect": {AuditLog: true, Logs: true},
	"no switch in effect":              {},
}

func initIncognitoCosts(sc *godog.ScenarioContext) {
	var w *incCostWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		store, err := openStore(ctx, ":memory:")
		if err != nil {
			return ctx, err
		}
		w = &incCostWorld{store: store, llm: llmtest.New()}
		w.settings.Incognito = incSwitches["all the switches in effect"]
		mode := incognito.New(w.current)
		if w.hist, err = history.New(history.Deps{Persisted: store, Memory: memstore.New(), Mode: mode}); err != nil {
			return ctx, err
		}
		w.tracker, err = cost.NewTracker(store, w.current,
			cost.WithClock(func() time.Time { return w.now }), cost.WithNotifier(w), cost.WithIncognito(mode))
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		_ = w.store.Close()
		return ctx, nil
	})

	step(sc, `^it is (\d{4}-\d{2}-\d{2}) at noon for the incognito costs$`, func(day string) error {
		d, err := time.ParseInLocation(time.DateOnly, day, time.UTC)
		w.now = d.Add(12 * time.Hour)
		return err
	})
	step(sc, `^the model "([^"]+)" of "([^"]+)" costs ([\d.]+) EUR per million input tokens and ([\d.]+) EUR per million output tokens$`,
		func(model, provider string, in, out float64) {
			w.settings.Pricing = append(w.settings.Pricing, ports.PriceRule{Provider: provider, Model: model, InputPerM: in, OutputPerM: out})
		})
	step(sc, `^a monthly budget of ([\d.]+) EUR for the incognito costs$`, func(limit float64) {
		w.settings.Budget = &ports.BudgetConfig{MonthlyLimit: limit, Currency: "EUR"}
	})
	step(sc, `^incognito stays off for the incognito costs$`, func() {})
	step(sc, `^incognito is turned on with (all the switches in effect|the History switch not in effect|no switch in effect)$`,
		func(ctx context.Context, switches string) error {
			w.settings.Incognito = incSwitches[switches]
			return w.hist.Activate(ctx)
		})
	step(sc, `^the user turned incognito off and on again$`, func(ctx context.Context) error {
		if err := w.hist.Deactivate(ctx); err != nil {
			return err
		}
		return w.hist.Activate(ctx)
	})
	step(sc, `^([\d.]+) EUR were already spent this month in the conversation "([^"]+)"$`, func(ctx context.Context, eur float64, title string) error {
		id := conversationID(title)
		if err := w.store.Save(ctx, ports.Conversation{ID: id, Title: title, CreatedAt: w.now, UpdatedAt: w.now}); err != nil {
			return err
		}
		tokens := int(math.Round(eur * 1e6))
		return w.tracker.Record(ctx, id, "anthropic", "claude-sonnet-5-5", ports.Usage{InputTokens: tokens})
	})
	step(sc, `^no budget notification was sent$`, func() error {
		if len(w.notes) != 0 {
			return fmt.Errorf("notifications %+v, expected none", w.notes)
		}
		return nil
	})
	step(sc, `^the user (?:sends|sent) a message that (?:uses|used) (\d+) input and (\d+) output tokens$`, func(ctx context.Context, in, out int) error {
		return w.send(ctx, in, out)
	})

	step(sc, `^the ledger holds one usage record for "([^"]+)" "([^"]+)" with (\d+) input and (\d+) output tokens costing ([\d.]+) EUR on (\d{4}-\d{2}-\d{2})$`,
		func(ctx context.Context, provider, model string, in, out int, eur, day string) error {
			r, err := w.ledgerRow(ctx)
			if err != nil {
				return err
			}
			if r.Provider != provider || r.Model != model || r.InputTokens != in || r.OutputTokens != out || amount(r.Cost) != eur {
				return fmt.Errorf("usage record %+v", r)
			}
			days, err := w.store.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupDay})
			if err != nil || len(days) != 1 || days[0].Key != day {
				return fmt.Errorf("usage days %+v (err %w), expected only %s", days, err, day)
			}
			return nil
		})
	step(sc, `^that usage record has no conversation$`, func(ctx context.Context) error {
		r, err := w.ledgerRow(ctx)
		if err != nil {
			return err
		}
		if r.Key != "" {
			return fmt.Errorf("the usage record carries the conversation %q", r.Key)
		}
		return nil
	})
	step(sc, `^that usage record belongs to the conversation the user is in$`, func(ctx context.Context) error {
		r, err := w.ledgerRow(ctx)
		if err != nil {
			return err
		}
		if cur := w.hist.Current(); cur == "" || r.Key != string(cur) {
			return fmt.Errorf("the usage record carries the conversation %q, the user is in %q", r.Key, cur)
		}
		return nil
	})

	step(sc, `^the monthly budget is "([^"]+)" with ([\d.]+) EUR spent of ([\d.]+) EUR$`, func(ctx context.Context, state, spentEUR, limit string) error {
		b, err := w.tracker.Budget(ctx)
		if err != nil {
			return err
		}
		if string(b.State) != state || amount(b.Spent) != spentEUR || amount(b.Limit) != limit {
			return fmt.Errorf("budget %+v", b)
		}
		return nil
	})
	step(sc, `^one budget notification was sent for ([\d.]+) EUR spent of ([\d.]+) EUR$`, func(spentEUR, limit string) error {
		if len(w.notes) != 1 {
			return fmt.Errorf("%d notifications %+v, expected 1", len(w.notes), w.notes)
		}
		n := w.notes[0]
		if n.Code != ports.NotifyBudgetExceeded || n.Params["spent"] != spentEUR || n.Params["limit"] != limit {
			return fmt.Errorf("notification %+v", n)
		}
		return nil
	})

	step(sc, `^the user sends a message that a sub-agent on "([^"]+)" "([^"]+)" carries out with (\d+) input and (\d+) output tokens$`,
		func(ctx context.Context, provider, model string, in, out int) error {
			return w.delegate(ctx, provider, model, in, out)
		})
	step(sc, `^nothing of the incognito conversation is saved$`, func(ctx context.Context) error {
		saved, err := w.store.List(ctx)
		if err != nil {
			return err
		}
		if len(saved) != 0 {
			return fmt.Errorf("%d conversation(s) saved %+v, expected none", len(saved), saved)
		}
		return nil
	})

	step(sc, `^the user opens the incognito costs screen$`, func(ctx context.Context) error { return w.open(ctx) })
	step(sc, `^the month totals (\d+) tokens and ([\d.]+) EUR$`, func(tokens int, eur string) error {
		if w.screen.Tokens != tokens || amount(w.screen.Cost) != eur {
			return fmt.Errorf("month total %d tokens, %s", w.screen.Tokens, amount(w.screen.Cost))
		}
		return nil
	})
	step(sc, `^the day (\d{4}-\d{2}-\d{2}) costs ([\d.]+) EUR on the incognito costs screen$`, func(day, eur string) error {
		for _, d := range w.screen.Days {
			if d.Day == day {
				if amount(d.Cost) != eur {
					return fmt.Errorf("day %s costs %s", day, amount(d.Cost))
				}
				return nil
			}
		}
		return fmt.Errorf("no day %s in %+v", day, w.screen.Days)
	})
	step(sc, `^the provider "([^"]+)" totals (\d+) tokens and ([\d.]+) EUR$`, func(provider string, tokens int, eur string) error {
		for _, p := range w.screen.Providers {
			if p.Provider == provider {
				if p.Tokens != tokens || amount(p.Cost) != eur {
					return fmt.Errorf("provider %s totals %d tokens, %s", provider, p.Tokens, amount(p.Cost))
				}
				return nil
			}
		}
		return fmt.Errorf("no provider %s in %+v", provider, w.screen.Providers)
	})
	step(sc, `^the incognito costs screen lists these conversation lines, in this order:$`, func(table *godog.Table) error {
		var want, got []string
		for _, row := range table.Rows[1:] {
			c := row.Cells
			want = append(want, strings.Join([]string{c[0].Value, c[1].Value, c[2].Value, c[3].Value, c[4].Value}, " | "))
		}
		for _, l := range w.screen.Conversations {
			kind := l.Title
			if l.Incognito {
				kind = "incognito"
			}
			models := make([]string, 0, len(l.Models))
			for _, m := range l.Models {
				models = append(models, fmt.Sprintf("%s (%s)", m.Model, m.Provider))
			}
			got = append(got, strings.Join([]string{kind, l.Title, strconv.Itoa(l.Tokens), amount(l.Cost), strings.Join(models, ", ")}, " | "))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("lines:\n%s\nexpected:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	step(sc, `^the incognito line has no title, no conversation to open and is not shown as deleted$`, func() error {
		l, ok := w.line("incognito")
		if !ok {
			return fmt.Errorf("no incognito line in %+v", w.screen.Conversations)
		}
		if l.Title != "" || l.ID != "" || l.Deleted {
			return fmt.Errorf("incognito line %+v", l)
		}
		return nil
	})
}
