package cost_test

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

// ledger est un registre en mémoire, regroupé par mois seulement.
type ledger struct{ records []ports.UsageRecord }

func (l *ledger) RecordUsage(_ context.Context, r ports.UsageRecord) error {
	l.records = append(l.records, r)
	return nil
}

func (l *ledger) UsageTotals(_ context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error) {
	var t ports.UsageTotal
	for _, r := range l.records {
		if (q.From.IsZero() || !r.At.Before(q.From)) && (q.To.IsZero() || r.At.Before(q.To)) {
			t.Cost += r.Cost
		}
	}
	return []ports.UsageTotal{t}, nil
}

type notifier struct{ got []ports.Notification }

func (n *notifier) Notify(_ context.Context, x ports.Notification) error {
	n.got = append(n.got, x)
	return nil
}

func settings() ports.Settings {
	return ports.Settings{
		Providers: []ports.ProviderConfig{
			{ID: "anthropic", Kind: "anthropic"},
			{ID: "openrouter", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1"},
			{ID: "lmstudio", Kind: "openai", BaseURL: "http://localhost:1234/v1"},
			{ID: "nas", Kind: "openai", BaseURL: "http://192.168.1.20:1234/v1", Local: true},
		},
		Pricing: []ports.PriceRule{
			{Provider: "anthropic", Model: "claude-*", InputPerM: 3, OutputPerM: 15},
			{Provider: "anthropic", Model: "claude-opus-*", InputPerM: 15, OutputPerM: 75},
			{Provider: "anthropic", Model: "claude-opus-5-5", InputPerM: 5, OutputPerM: 25},
			{Provider: "*", Model: "*", InputPerM: 1, OutputPerM: 2},
			{Provider: "lmstudio", Model: "*", InputPerM: 99, OutputPerM: 99},
		},
		Budget: &ports.BudgetConfig{MonthlyLimit: 10, Currency: "EUR"},
	}
}

func TestComputeFromGrid(t *testing.T) {
	u := ports.Usage{InputTokens: 1_000_000, OutputTokens: 100_000}
	cases := []struct {
		provider, model string
		want            float64
	}{
		{"anthropic", "claude-sonnet-5-5", 3 + 1.5}, // préfixe
		{"anthropic", "claude-opus-5", 15 + 7.5},    // préfixe le plus long
		{"anthropic", "claude-opus-5-5", 5 + 2.5},   // nom exact
		{"openrouter", "mistral-large", 1 + 0.2},    // règle générale
		{"lmstudio", "qwen-3-32b", 0},               // local : coût nul malgré la grille
		{"nas", "gemma", 0},                         // déclaré local
	}
	for _, c := range cases {
		got, priced := cost.Compute(settings(), c.provider, c.model, u)
		if !priced || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s/%s : %v (connu : %v), attendu %v", c.provider, c.model, got, priced, c.want)
		}
	}
	s := settings()
	s.Pricing = nil
	if _, priced := cost.Compute(s, "anthropic", "claude-x", u); priced {
		t.Error("un modèle distant hors grille doit avoir un coût inconnu")
	}
}

func TestIsLocal(t *testing.T) {
	for url, want := range map[string]bool{
		"http://localhost:1234/v1": true, "http://127.0.0.1:8080": true, "http://[::1]:1234": true,
		"https://openrouter.ai/api/v1": false, "": false,
	} {
		if got := cost.IsLocal(ports.ProviderConfig{BaseURL: url}); got != want {
			t.Errorf("%q : %v, attendu %v", url, got, want)
		}
	}
}

func TestRecordKeepsTokensOfLocalModels(t *testing.T) {
	l := &ledger{}
	tr, err := cost.NewTracker(l, settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Record(context.Background(), "c1", "lmstudio", "qwen", ports.Usage{InputTokens: 500, OutputTokens: 20}); err != nil {
		t.Fatal(err)
	}
	r := l.records[0]
	if r.Provider != "lmstudio" || r.Model != "qwen" || !r.Local || r.Cost != 0 || !r.Priced || r.InputTokens != 500 || r.OutputTokens != 20 {
		t.Fatalf("enregistrement = %+v", r)
	}
}

func TestBudgetAlertOncePerMonth(t *testing.T) {
	l, n := &ledger{}, &notifier{}
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	tr, _ := cost.NewTracker(l, settings, cost.WithNotifier(n), cost.WithClock(func() time.Time { return now }))
	ctx := context.Background()
	big := ports.Usage{InputTokens: 1_000_000} // 3 € avec claude-sonnet
	record := func() {
		t.Helper()
		if err := tr.Record(ctx, "c1", "anthropic", "claude-sonnet-5-5", big); err != nil {
			t.Fatal(err)
		}
	}

	record()
	record()
	if b, _ := tr.Budget(ctx); b.State != cost.BudgetOK || len(n.got) != 0 {
		t.Fatalf("6 € sur 10 : état %s, %d alertes", b.State, len(n.got))
	}
	record()
	if b, _ := tr.Budget(ctx); b.State != cost.BudgetWarning {
		t.Fatalf("9 € sur 10 : état %s", b.State)
	}
	record()
	record()
	b, _ := tr.Budget(ctx)
	if b.State != cost.BudgetExceeded || len(n.got) != 1 {
		t.Fatalf("15 € sur 10 : état %s, %d alertes (attendu une seule)", b.State, len(n.got))
	}
	alert := n.got[0]
	if alert.Source != "budget" || alert.Target.View != "costs" || alert.Code != ports.NotifyBudgetExceeded ||
		alert.Params["limit"] != "10.00" || alert.Params["currency"] != "EUR" || !strings.HasPrefix(alert.Params["spent"], "1") {
		t.Errorf("alerte = %+v", alert)
	}

	// Le mois suivant, le compteur repart de zéro.
	now = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if b, _ := tr.Budget(ctx); b.State != cost.BudgetOK || b.Spent != 0 || b.Month != "2026-12" {
		t.Fatalf("nouveau mois : %+v", b)
	}
	for range 4 {
		record()
	}
	if len(n.got) != 2 {
		t.Fatalf("%d alertes, attendu une nouvelle alerte en décembre", len(n.got))
	}
}

func TestNoBudget(t *testing.T) {
	s := settings()
	s.Budget = nil
	tr, _ := cost.NewTracker(&ledger{}, func() ports.Settings { return s })
	if b, err := tr.Budget(context.Background()); err != nil || b.State != cost.BudgetNone {
		t.Fatalf("%+v, %v", b, err)
	}
}

type fakeMode struct{ ports.Incognito }

func (fakeMode) State() ports.IncognitoState { return ports.IncognitoState{Active: true} }

func TestRecordAnonymisesIncognito(t *testing.T) {
	u := ports.Usage{InputTokens: 10}
	cases := map[string]struct {
		opts []cost.Option
		conv ports.ConversationID
		want ports.ConversationID
	}{
		"incognito on":          {[]cost.Option{cost.WithIncognito(fakeMode{})}, "c1", ""},
		"late incognito record": {[]cost.Option{cost.WithIncognitoConversation(func(id ports.ConversationID) bool { return id == "c1" })}, "c1", ""},
		"other conversation":    {[]cost.Option{cost.WithIncognitoConversation(func(id ports.ConversationID) bool { return id == "c1" })}, "c2", "c2"},
		"no option":             {nil, "c1", "c1"},
	}
	for name, tc := range cases {
		l := &ledger{}
		tr, err := cost.NewTracker(l, settings, tc.opts...)
		if err != nil {
			t.Fatal(err)
		}
		if err := tr.Record(context.Background(), tc.conv, "anthropic", "claude-sonnet", u); err != nil {
			t.Fatal(err)
		}
		if got := l.records[0].Conversation; got != tc.want {
			t.Errorf("%s: conversation %q, want %q", name, got, tc.want)
		}
	}
}
