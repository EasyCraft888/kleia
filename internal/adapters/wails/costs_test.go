package wails_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// failingList is a store whose list fails.
type failingList struct{ ports.ConversationStore }

func (failingList) List(context.Context) ([]ports.ConversationSummary, error) {
	return nil, errors.New("disk")
}

func TestCostServiceMonths(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	settings := func() ports.Settings {
		return ports.Settings{Pricing: []ports.PriceRule{{Provider: "*", Model: "*", InputPerM: 1, OutputPerM: 1}}}
	}
	tracker, _ := cost.NewTracker(store, settings, cost.WithClock(func() time.Time { return now }))
	if err := tracker.Record(ctx, "c", "anthropic", "claude-haiku-5", ports.Usage{InputTokens: 1_000_000}); err != nil {
		t.Fatal(err)
	}
	service := wails.NewCostService(tracker, store, settings)

	current, err := service.Summary(ctx, "")
	if err != nil || current.Currency != wails.DefaultCurrency || current.Budget == nil || current.Budget.State != "none" ||
		len(current.Conversations) != 1 || !current.Conversations[0].Deleted {
		t.Errorf("current month %+v, %v", current, err)
	}

	future, err := service.Summary(ctx, "2027-03")
	if err != nil || future.Month != "2027-03" || future.Tokens != 0 || future.Budget != nil ||
		len(future.Conversations) != 0 || future.Conversations == nil || len(future.Days) != 31 {
		t.Errorf("future month %+v, %v", future, err)
	}

	if _, err := service.Summary(ctx, "2026-13"); !isCode(err, errcode.CostsInvalidMonth) {
		t.Errorf("month 13: %v", err)
	}

	broken := wails.NewCostService(tracker, failingList{store}, settings)
	if _, err := broken.Summary(ctx, ""); !isCode(err, errcode.Internal) {
		t.Errorf("store failure: %v", err)
	}
}

func isCode(err error, code errcode.Code) bool {
	coded, ok := errcode.As(err)
	return ok && coded.Code == code
}
