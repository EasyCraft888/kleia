package cost

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// Amount is the usage of an aggregate: tokens (input + output), the known
// cost and the number of exchanges whose cost is unknown.
type Amount struct {
	Tokens   int
	Cost     float64
	Unpriced int // model calls whose cost is unknown, not in Cost
}

func (a *Amount) add(t ports.UsageTotal) {
	a.Tokens += t.InputTokens + t.OutputTokens
	a.Cost += t.Cost
	a.Unpriced += t.Unpriced
}

// DayCost is the cost of a day of the month.
type DayCost struct {
	Day      string // YYYY-MM-DD
	Cost     float64
	Unpriced int
}

// ProviderCost is the usage of a provider over the month.
type ProviderCost struct {
	Provider string
	Amount
}

// ModelCost is the usage of a model within a conversation.
type ModelCost struct {
	Provider string
	Model    string
	Amount
}

// ConversationCost is the usage of a conversation over the month, with its
// models by decreasing cost.
type ConversationCost struct {
	ID ports.ConversationID
	Amount
	Models []ModelCost
}

// Summary is the usage of a month: every aggregate comes from the same
// ledger rows, so the total is the sum of the conversations and of the
// providers.
type Summary struct {
	Month string // YYYY-MM
	Today string // YYYY-MM-DD, the clock's day
	Amount
	Days          []DayCost // every day of the month, in order
	Providers     []ProviderCost
	Conversations []ConversationCost
	Budget        *Budget // the current month only
}

// Summary returns the usage of the month holding month (the zero time: the
// current month). Month bounds are taken in the clock's location.
func (t *Tracker) Summary(ctx context.Context, month time.Time) (Summary, error) {
	now := t.now()
	if month.IsZero() {
		month = now
	}
	start := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, now.Location())
	end := start.AddDate(0, 1, 0)
	out := Summary{Month: start.Format("2006-01"), Today: now.Format(time.DateOnly)}

	rows, err := t.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupConversationModel, From: start, To: end})
	if err != nil {
		return out, fmt.Errorf("cost: %w", err)
	}
	days, err := t.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupDay, From: start, To: end})
	if err != nil {
		return out, fmt.Errorf("cost: %w", err)
	}
	for _, r := range rows {
		out.add(r)
	}
	out.Providers = byProvider(rows)
	out.Conversations = byConversation(rows)
	out.Days = everyDay(start, end, days)
	if out.Month == now.Format("2006-01") {
		b := t.budget(out.Month, out.Cost, out.Unpriced)
		out.Budget = &b
	}
	return out, nil
}

func byProvider(rows []ports.UsageTotal) []ProviderCost {
	index := map[string]int{}
	var out []ProviderCost
	for _, r := range rows {
		i, ok := index[r.Provider]
		if !ok {
			i = len(out)
			index[r.Provider] = i
			out = append(out, ProviderCost{Provider: r.Provider})
		}
		out[i].add(r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Cost != out[j].Cost {
			return out[i].Cost > out[j].Cost
		}
		return out[i].Provider < out[j].Provider
	})
	return out
}

func byConversation(rows []ports.UsageTotal) []ConversationCost {
	index := map[string]int{}
	var out []ConversationCost
	for _, r := range rows {
		i, ok := index[r.Key]
		if !ok {
			i = len(out)
			index[r.Key] = i
			out = append(out, ConversationCost{ID: ports.ConversationID(r.Key)})
		}
		out[i].add(r)
		m := ModelCost{Provider: r.Provider, Model: r.Model}
		m.add(r)
		out[i].Models = append(out[i].Models, m)
	}
	for _, c := range out {
		sort.SliceStable(c.Models, func(i, j int) bool { return c.Models[i].Cost > c.Models[j].Cost })
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Cost != out[j].Cost {
			return out[i].Cost > out[j].Cost
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// everyDay gives every day of [start, end) its cost, zero when nothing was
// recorded.
func everyDay(start, end time.Time, totals []ports.UsageTotal) []DayCost {
	byDay := make(map[string]ports.UsageTotal, len(totals))
	for _, t := range totals {
		byDay[t.Key] = t
	}
	var out []DayCost
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		t := byDay[key]
		out = append(out, DayCost{Day: key, Cost: t.Cost, Unpriced: t.Unpriced})
	}
	return out
}
