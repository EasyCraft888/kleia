package wails_test

import (
	"context"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

type staticModels struct{}

func (staticModels) LLM(string, string) (ports.LLM, error) { return nil, nil }
func (staticModels) Default() (session.Model, bool) {
	return session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, true
}
func (staticModels) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}},
		{Model: session.Model{Provider: "lmstudio", Model: "qwen3-32b"}, Local: true},
	}
}

func TestModelService(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	now := time.Now()
	if err := store.Save(ctx, ports.Conversation{ID: "c", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	settings := func() ports.Settings {
		return ports.Settings{
			Budget:  &ports.BudgetConfig{MonthlyLimit: 20, Currency: "USD"},
			Pricing: []ports.PriceRule{{Provider: "*", Model: "*", InputPerM: 1e6, OutputPerM: 1e6}},
		}
	}
	tracker, _ := cost.NewTracker(store, settings)
	sessions, _ := session.New(session.Deps{Store: store, Models: staticModels{}})
	svc := wails.NewModelService(sessions, staticModels{}, tracker, settings)

	if got := svc.List(); len(got) != 2 || !got[1].Local {
		t.Fatalf("list %+v", got)
	}
	if err := svc.SetModel(ctx, "c", "lmstudio", "qwen3-32b"); err != nil {
		t.Fatal(err)
	}
	sel, err := svc.Selection(ctx, "c")
	if err != nil || sel == nil || sel.Model != "qwen3-32b" || !sel.Local {
		t.Fatalf("selection %+v %v", sel, err)
	}
	if err := svc.SetModel(ctx, "c", "nope", "x"); err == nil {
		t.Error("unknown model accepted")
	}
	if _, err := svc.Selection(ctx, "missing"); err == nil {
		t.Error("missing conversation")
	} else if c, _ := errcode.As(err); c.Code != errcode.ConversationNotFound {
		t.Errorf("%v", err)
	}
	if err := tracker.Record(ctx, "c", "anthropic", "claude-sonnet-5-5", ports.Usage{InputTokens: 2, OutputTokens: 3}); err != nil {
		t.Fatal(err)
	}
	u, err := svc.Usage(ctx, "c")
	if err != nil || u.Tokens != 5 || u.Cost != 5 || u.Currency != "USD" {
		t.Errorf("usage %+v %v", u, err)
	}
}
