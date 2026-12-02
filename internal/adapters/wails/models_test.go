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
	service := wails.NewModelService(sessions, staticModels{}, tracker, settings)

	got := service.List(ctx)
	if len(got) != 2 || !got[1].Local {
		t.Fatalf("list %+v", got)
	}
	if capabilities := got[0].Capabilities; fmt.Sprint(capabilities.Reads) != "[image pdf]" || capabilities.MaxImageBytes != 5<<20 || capabilities.MaxImages != 100 {
		t.Errorf("capabilities %+v", capabilities)
	}
	if encoded, _ := json.Marshal(got[1].Capabilities); string(encoded) != `{"reads":[],"maxImageBytes":0,"maxImages":0}` {
		t.Errorf("no capability: %s", encoded)
	}
	if err := service.SetModel(ctx, "c", "lmstudio", "qwen3-32b"); err != nil {
		t.Fatal(err)
	}
	selected, err := service.Selection(ctx, "c")
	if err != nil || selected == nil || selected.Model != "qwen3-32b" || !selected.Local {
		t.Fatalf("selection %+v %v", selected, err)
	}
	if err := service.SetModel(ctx, "c", "nope", "x"); err == nil {
		t.Error("unknown model accepted")
	}
	if _, err := service.Selection(ctx, "missing"); err == nil {
		t.Error("missing conversation")
	} else if coded, _ := errcode.As(err); coded.Code != errcode.ConversationNotFound {
		t.Errorf("%v", err)
	}
	if err := tracker.Record(ctx, "c", "anthropic", "claude-sonnet-5-5", ports.Usage{InputTokens: 2, OutputTokens: 3}); err != nil {
		t.Fatal(err)
	}
	usage, err := service.Usage(ctx, "c")
	if err != nil || usage.Tokens != 5 || usage.Cost != 5 || usage.Currency != "USD" {
		t.Errorf("usage %+v %v", usage, err)
	}
}

// discovering reads images only once Discover has been called.
type discovering struct {
	staticModels
	asked *bool
}

func (discovery discovering) Discover(context.Context, session.Model) { *discovery.asked = true }
func (discovery discovering) Available() []session.ModelInfo {
	return []session.ModelInfo{{Model: session.Model{Provider: "anthropic", Model: "claude-sonnet-5-5"}, Capabilities: ports.Capabilities{Images: *discovery.asked}}}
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
	service := wails.NewModelService(sessions, models, nil, func() ports.Settings { return ports.Settings{} })
	selected, err := service.Selection(ctx, "")
	if err != nil || selected == nil || fmt.Sprint(selected.Capabilities.Reads) != "[image]" {
		t.Fatalf("selection %+v %v", selected, err)
	}
}
