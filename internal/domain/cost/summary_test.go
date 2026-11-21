package cost_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

// rowsLedger answers each group with fixed rows and keeps the queries.
type rowsLedger struct {
	rows    map[ports.UsageGroup][]ports.UsageTotal
	queries []ports.UsageQuery
	err     error
}

func (l *rowsLedger) RecordUsage(context.Context, ports.UsageRecord) error { return nil }

func (l *rowsLedger) UsageTotals(_ context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error) {
	l.queries = append(l.queries, q)
	return l.rows[q.Group], l.err
}

func TestSummaryAggregatesOneLedgerRead(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tzdata")
	}
	now := time.Date(2026, 2, 10, 9, 0, 0, 0, paris)
	l := &rowsLedger{rows: map[ports.UsageGroup][]ports.UsageTotal{
		ports.GroupConversationModel: {
			{Key: "a", Provider: "anthropic", Model: "claude-haiku-5", InputTokens: 10, OutputTokens: 5, Cost: 1},
			{Key: "a", Provider: "openrouter", Model: "openai/gpt-5.1", InputTokens: 1, Cost: 3},
			{Key: "b", Provider: "anthropic", Model: "claude-haiku-5", InputTokens: 4, Cost: 4},
			{Key: "c", Provider: "openrouter", Model: "x/y", InputTokens: 2, Unpriced: 1},
		},
		ports.GroupDay: {{Key: "2026-02-10", Cost: 8, Unpriced: 1}},
	}}
	s := settings()
	s.Budget = &ports.BudgetConfig{MonthlyLimit: 10, Currency: "EUR"}
	tr, _ := cost.NewTracker(l, func() ports.Settings { return s }, cost.WithClock(func() time.Time { return now }))

	sum, err := tr.Summary(context.Background(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Month != "2026-02" || sum.Today != "2026-02-10" || sum.Tokens != 22 || sum.Cost != 8 || sum.Unpriced != 1 {
		t.Errorf("summary %+v", sum.Amount)
	}
	for _, q := range l.queries {
		if !q.From.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, paris)) || !q.To.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, paris)) {
			t.Errorf("bounds %v – %v", q.From, q.To)
		}
	}
	if len(sum.Days) != 28 || sum.Days[9].Cost != 8 || sum.Days[9].Unpriced != 1 || sum.Days[0].Cost != 0 {
		t.Errorf("days %+v", sum.Days)
	}
	// a and b tie at 4: the id breaks the tie.
	if len(sum.Conversations) != 3 || sum.Conversations[0].ID != "a" || sum.Conversations[1].ID != "b" ||
		sum.Conversations[0].Models[0].Model != "openai/gpt-5.1" || sum.Conversations[0].Tokens != 16 {
		t.Errorf("conversations %+v", sum.Conversations)
	}
	if len(sum.Providers) != 2 || sum.Providers[0].Provider != "anthropic" || sum.Providers[0].Cost != 5 ||
		sum.Providers[1].Unpriced != 1 {
		t.Errorf("providers %+v", sum.Providers)
	}
	if b := sum.Budget; b == nil || b.State != cost.BudgetWarning || b.Spent != 8 || b.Unpriced != 1 || b.Month != "2026-02" {
		t.Errorf("budget %+v", sum.Budget)
	}

	past, err := tr.Summary(context.Background(), time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || past.Month != "2025-12" || past.Budget != nil || len(past.Days) != 31 {
		t.Errorf("past month %+v, %v", past, err)
	}
}

func TestSummaryLedgerFailure(t *testing.T) {
	tr, _ := cost.NewTracker(&rowsLedger{err: errors.New("disk")}, settings)
	if _, err := tr.Summary(context.Background(), time.Time{}); err == nil {
		t.Error("a ledger failure must be returned")
	}
	if _, err := tr.Budget(context.Background()); err == nil {
		t.Error("a ledger failure must be returned")
	}
}
