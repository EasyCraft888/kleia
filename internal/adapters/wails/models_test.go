package wails_test

import (
	"context"
	"encoding/json"
	"fmt"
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

func (staticModels) LLM(string, string) (ports.LLM, error)   { return nil, nil }
func (staticModels) Discover(context.Context, session.Model) {}
func (staticModels) Default() (session.Model, bool) {
	return session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, true
}
func (staticModels) Available() []session.ModelInfo {
	return []session.ModelInfo{
		{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, Capabilities: ports.Capabilities{
			Images: true, PDF: true, MaxImageBytes: 5 << 20, MaxImages: 100,
		}},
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

	got := svc.List(ctx)
	if len(got) != 2 || !got[1].Local {
		t.Fatalf("list %+v", got)
	}
	if c := got[0].Capabilities; fmt.Sprint(c.Reads) != "[image pdf]" || c.MaxImageBytes != 5<<20 || c.MaxImages != 100 {
		t.Errorf("capabilities %+v", c)
	}
	if b, _ := json.Marshal(got[1].Capabilities); string(b) != `{"reads":[],"maxImageBytes":0,"maxImages":0}` {
		t.Errorf("no capability: %s", b)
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

// discovering reads images only once Discover has been called.
type discovering struct {
	staticModels
	asked *bool
}

func (d discovering) Discover(context.Context, session.Model) { *d.asked = true }
func (d discovering) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, Capabilities: ports.Capabilities{Images: *d.asked}}}
}

// Selection gives the capabilities as discovered, for the composer (E17-4).
func TestSelectionDiscovers(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	models := discovering{asked: new(bool)}
	sessions, _ := session.New(session.Deps{Store: store, Models: models})
	svc := wails.NewModelService(sessions, models, nil, func() ports.Settings { return ports.Settings{} })
	sel, err := svc.Selection(ctx, "")
	if err != nil || sel == nil || fmt.Sprint(sel.Capabilities.Reads) != "[image]" {
		t.Fatalf("selection %+v %v", sel, err)
	}
}

// Acquire and Release: these doubles hold nothing.
func (staticModels) Acquire(context.Context, ports.ConversationID, string) error { return nil }
func (staticModels) Release(context.Context, ports.ConversationID, string) error { return nil }
