package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

// costSummaryJSON is the costs screen as the frontend receives it: the JSON
// of wails.CostSummary. The steps check the wire contract, not Go fields.
type costSummaryJSON struct {
	Month    string  `json:"month"`
	Today    string  `json:"today"`
	Currency string  `json:"currency"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
	Budget   *struct {
		State    string  `json:"state"`
		Limit    float64 `json:"limit"`
		Spent    float64 `json:"spent"`
		Unpriced int     `json:"unpriced"`
	} `json:"budget"`
	Days []struct {
		Day      string  `json:"day"`
		Cost     float64 `json:"cost"`
		Unpriced int     `json:"unpriced"`
	} `json:"days"`
	Providers []struct {
		Provider string  `json:"provider"`
		Tokens   int     `json:"tokens"`
		Cost     float64 `json:"cost"`
		Unpriced int     `json:"unpriced"`
	} `json:"providers"`
	Conversations []costRowJSON `json:"conversations"`
}

type costRowJSON struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Deleted  bool    `json:"deleted"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
	Models   []struct {
		Provider string  `json:"provider"`
		Model    string  `json:"model"`
		Tokens   int     `json:"tokens"`
		Cost     float64 `json:"cost"`
		Unpriced int     `json:"unpriced"`
	} `json:"models"`
}

type costsWorld struct {
	store    *sqlite.Store
	tracker  *cost.Tracker
	settings ports.Settings
	today    time.Time
	now      time.Time
	raw      []byte
	refusal  error
}

// errCostScreenMissing marks the binding E7-11 has not delivered yet:
// wails.NewCostService(tracker *cost.Tracker, conversations
// ports.ConversationStore, settings func() ports.Settings) and its
// Summary(ctx context.Context, month string) (wails.CostSummary, error).
var errCostScreenMissing = errors.New("wails.CostService not delivered (E7-11)")

// call is the only place the steps reach the costs screen's binding. Once
// wails.NewCostService exists, its body becomes:
//
//	svc := wails.NewCostService(w.tracker, w.store, w.current)
//	out, err := svc.Summary(context.Background(), month)
//	if err != nil {
//		return nil, err
//	}
//	return json.Marshal(out)
func (w *costsWorld) call(month string) ([]byte, error) {
	return nil, fmt.Errorf("%q: %w", month, errCostScreenMissing)
}

func (w *costsWorld) current() ports.Settings { return w.settings }

func (w *costsWorld) summary() (costSummaryJSON, error) {
	var s costSummaryJSON
	if w.refusal != nil {
		return s, fmt.Errorf("refused: %w", w.refusal)
	}
	if err := json.Unmarshal(w.raw, &s); err != nil {
		return s, fmt.Errorf("costs screen JSON: %w", err)
	}
	return s, nil
}

// conversationID is the store id of a conversation named in a scenario.
func conversationID(title string) ports.ConversationID {
	return ports.ConversationID(strings.ReplaceAll(strings.ToLower(title), " ", "-"))
}

func amount(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }

func (w *costsWorld) row(title string) (costRowJSON, error) {
	s, err := w.summary()
	if err != nil {
		return costRowJSON{}, err
	}
	for _, r := range s.Conversations {
		if r.ID == string(conversationID(title)) {
			return r, nil
		}
	}
	return costRowJSON{}, fmt.Errorf("no row for %q in %+v", title, s.Conversations)
}

var quoted = regexp.MustCompile(`"([^"]+)"`)

func initCosts(sc *godog.ScenarioContext) {
	var w *costsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		store, err := sqlite.Open(ctx, ":memory:")
		if err != nil {
			return ctx, err
		}
		w = &costsWorld{store: store}
		w.tracker, err = cost.NewTracker(store, w.current, cost.WithClock(func() time.Time { return w.now }))
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		_ = w.store.Close()
		return ctx, err
	})

	sc.Step(`^today is (\d{4}-\d{2}-\d{2})$`, func(day string) error {
		d, err := time.ParseInLocation(time.DateOnly, day, time.UTC)
		w.today, w.now = d.Add(12*time.Hour), d.Add(12*time.Hour)
		return err
	})
	sc.Step(`^the price grid, in EUR per million tokens:$`, func(table *godog.Table) error {
		for _, row := range table.Rows[1:] {
			in, err := strconv.ParseFloat(row.Cells[2].Value, 64)
			if err != nil {
				return err
			}
			out, err := strconv.ParseFloat(row.Cells[3].Value, 64)
			if err != nil {
				return err
			}
			w.settings.Pricing = append(w.settings.Pricing, ports.PriceRule{
				Provider: row.Cells[0].Value, Model: row.Cells[1].Value, InputPerM: in, OutputPerM: out,
			})
		}
		return nil
	})
	sc.Step(`^the conversations (.+) exist$`, func(ctx context.Context, list string) error {
		for _, m := range quoted.FindAllStringSubmatch(list, -1) {
			if err := w.store.Save(ctx, ports.Conversation{
				ID: conversationID(m[1]), Title: m[1], CreatedAt: w.today, UpdatedAt: w.today,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^the following usage was recorded:$`, func(ctx context.Context, table *godog.Table) error {
		defer func() { w.now = w.today }()
		for _, row := range table.Rows[1:] {
			d, err := time.ParseInLocation(time.DateOnly, row.Cells[0].Value, time.UTC)
			if err != nil {
				return err
			}
			in, err := strconv.Atoi(row.Cells[4].Value)
			if err != nil {
				return err
			}
			out, err := strconv.Atoi(row.Cells[5].Value)
			if err != nil {
				return err
			}
			w.now = d.Add(12 * time.Hour)
			if err := w.tracker.Record(ctx, conversationID(row.Cells[1].Value), row.Cells[2].Value, row.Cells[3].Value,
				ports.Usage{InputTokens: in, OutputTokens: out}); err != nil {
				return err
			}
		}
		return nil
	})
	sc.Step(`^a monthly budget of ([\d.]+) EUR$`, func(limit float64) {
		w.settings.Budget = &ports.BudgetConfig{MonthlyLimit: limit, Currency: "EUR"}
	})

	sc.Step(`^the user opens the costs screen$`, func() {
		w.raw, w.refusal = w.call("")
	})
	sc.Step(`^the user opens the costs screen for "([^"]*)"$`, func(month string) {
		w.raw, w.refusal = w.call(month)
	})

	sc.Step(`^the costs screen shows the month "([^"]+)" in "([^"]+)"$`, func(month, currency string) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		if s.Month != month || s.Currency != currency || s.Today != w.today.Format(time.DateOnly) {
			return fmt.Errorf("month %q, currency %q, today %q", s.Month, s.Currency, s.Today)
		}
		return nil
	})
	sc.Step(`^the costs screen lists the conversations:$`, func(table *godog.Table) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, strings.Join([]string{
				string(conversationID(row.Cells[0].Value)), row.Cells[0].Value, row.Cells[1].Value,
				row.Cells[2].Value, row.Cells[3].Value, row.Cells[4].Value,
			}, " | "))
		}
		for _, r := range s.Conversations {
			models := make([]string, 0, len(r.Models))
			for _, m := range r.Models {
				models = append(models, fmt.Sprintf("%s (%s)", m.Model, m.Provider))
			}
			got = append(got, strings.Join([]string{
				r.ID, r.Title, strings.Join(models, ", "),
				strconv.Itoa(r.Tokens), amount(r.Cost), strconv.Itoa(r.Unpriced),
			}, " | "))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("rows:\n%s\nexpected:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	monthTotal := func(tokens int, cost string, unpriced int) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		if s.Tokens != tokens || amount(s.Cost) != cost || s.Unpriced != unpriced {
			return fmt.Errorf("total %d tokens, %s, %d unpriced", s.Tokens, amount(s.Cost), s.Unpriced)
		}
		return nil
	}
	sc.Step(`^the month total is (\d+) tokens for ([\d.]+) EUR$`, func(tokens int, cost string) error {
		return monthTotal(tokens, cost, 0)
	})
	sc.Step(`^the month total is (\d+) tokens for ([\d.]+) EUR, (\d+) usages? with an unknown cost excluded$`, monthTotal)
	sc.Step(`^the month total is the sum of the conversation rows$`, func() error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		tokens, cost, unpriced := 0, 0.0, 0
		for _, r := range s.Conversations {
			tokens, cost, unpriced = tokens+r.Tokens, cost+r.Cost, unpriced+r.Unpriced
		}
		if tokens != s.Tokens || amount(cost) != amount(s.Cost) || unpriced != s.Unpriced || len(s.Conversations) == 0 {
			return fmt.Errorf("rows %d tokens %s %d unpriced, total %d tokens %s %d unpriced",
				tokens, amount(cost), unpriced, s.Tokens, amount(s.Cost), s.Unpriced)
		}
		return nil
	})
	sc.Step(`^the provider totals are:$`, func(table *godog.Table) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		var want, got []string
		for _, row := range table.Rows[1:] {
			want = append(want, strings.Join([]string{row.Cells[0].Value, row.Cells[1].Value, row.Cells[2].Value, row.Cells[3].Value}, " | "))
		}
		for _, p := range s.Providers {
			got = append(got, strings.Join([]string{p.Provider, strconv.Itoa(p.Tokens), amount(p.Cost), strconv.Itoa(p.Unpriced)}, " | "))
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			return fmt.Errorf("providers:\n%s\nexpected:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		return nil
	})
	dayCost := func(day, cost string, unpriced int) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		for _, d := range s.Days {
			if d.Day == day {
				if amount(d.Cost) != cost || d.Unpriced != unpriced {
					return fmt.Errorf("day %s: %s, %d unpriced", day, amount(d.Cost), d.Unpriced)
				}
				return nil
			}
		}
		return fmt.Errorf("no day %s in %+v", day, s.Days)
	}
	sc.Step(`^the day (\d{4}-\d{2}-\d{2}) costs ([\d.]+) EUR$`, func(day, cost string) error {
		return dayCost(day, cost, 0)
	})
	sc.Step(`^the day (\d{4}-\d{2}-\d{2}) costs ([\d.]+) EUR, (\d+) usages? with an unknown cost excluded$`, dayCost)
	sc.Step(`^the costs screen has the (\d+) days from (\d{4}-\d{2}-\d{2}) to (\d{4}-\d{2}-\d{2})$`, func(n int, first, last string) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		start, err := time.Parse(time.DateOnly, first)
		if err != nil {
			return err
		}
		if len(s.Days) != n || s.Days[n-1].Day != last {
			return fmt.Errorf("%d days: %+v", len(s.Days), s.Days)
		}
		for i, d := range s.Days {
			if want := start.AddDate(0, 0, i).Format(time.DateOnly); d.Day != want {
				return fmt.Errorf("day %d is %s, expected %s", i, d.Day, want)
			}
		}
		return nil
	})
	sc.Step(`^the costs screen marks (\d{4}-\d{2}-\d{2}) as today$`, func(day string) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		if s.Today != day {
			return fmt.Errorf("today %q", s.Today)
		}
		return nil
	})
	sc.Step(`^the budget is "([^"]+)" with ([\d.]+) EUR spent of ([\d.]+) EUR$`, func(state, spent, limit string) error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		if b := s.Budget; b == nil || b.State != state || amount(b.Spent) != spent || amount(b.Limit) != limit {
			return fmt.Errorf("budget %+v", b)
		}
		return nil
	})
	sc.Step(`^the costs screen carries no budget$`, func() error {
		s, err := w.summary()
		if err != nil {
			return err
		}
		if s.Budget != nil {
			return fmt.Errorf("budget %+v on a past month", s.Budget)
		}
		return nil
	})
	sc.Step(`^the conversation "([^"]+)" is listed as deleted, without a title, for (\d+) tokens and ([\d.]+) EUR$`,
		func(title string, tokens int, cost string) error {
			r, err := w.row(title)
			if err != nil {
				return err
			}
			if !r.Deleted || r.Title != "" || r.Tokens != tokens || amount(r.Cost) != cost {
				return fmt.Errorf("row %+v", r)
			}
			return nil
		})
	sc.Step(`^the costs screen refuses it with the error code "([^"]+)" and the parameter "([^"]+)" = "([^"]+)"$`,
		func(code, key, value string) error {
			got := wails.Classify(w.refusal)
			if got == nil || string(got.Code) != code || got.Params[key] != value {
				return fmt.Errorf("refusal %w", w.refusal)
			}
			return nil
		})
}
