package cost_test

import (
	"math"
	"testing"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/ports"
)

func TestComputeSources(t *testing.T) {
	anthropic := ports.ProviderConfig{ID: "anthropic", Kind: "anthropic"}
	openai := ports.ProviderConfig{ID: "openai", Kind: "openai"}
	local := ports.ProviderConfig{ID: "lm", Kind: "openai", BaseURL: "http://localhost:1234/v1"}
	reported := ports.Usage{InputTokens: 10, OutputTokens: 10, Cost: 0.5, Reported: true}
	cases := []struct {
		name     string
		settings ports.Settings
		provider string
		model    string
		usage    ports.Usage
		cost     float64
		priced   bool
	}{
		{"local is free even when a cost is reported",
			ports.Settings{Providers: []ports.ProviderConfig{local}}, "lm", "qwen", reported, 0, true},
		{"reported cost wins over the grid",
			ports.Settings{Providers: []ports.ProviderConfig{openai}, Pricing: []ports.PriceRule{{Provider: "*", Model: "*", InputPerM: 1e6, OutputPerM: 1e6}}},
			"openai", "x", reported, 0.5, true},
		{"grid rule without cache rates bills the cache at the input rate",
			ports.Settings{Pricing: []ports.PriceRule{{Provider: "p", Model: "*", InputPerM: 2, OutputPerM: 0}}},
			"p", "m", ports.Usage{InputTokens: 1_000_000, CacheReadTokens: 500_000, CacheWriteTokens: 500_000}, 2, true},
		{"grid rule with cache rates",
			ports.Settings{Pricing: []ports.PriceRule{{Provider: "p", Model: "*", InputPerM: 2, CacheReadPerM: 1, CacheWritePerM: 4}}},
			"p", "m", ports.Usage{InputTokens: 1_000_000, CacheReadTokens: 500_000, CacheWriteTokens: 500_000}, 2.5, true},
		{"unknown provider has no built-in price",
			ports.Settings{}, "anthropic", "claude-sonnet-5-5", ports.Usage{InputTokens: 1}, 0, false},
		{"built-in price of an OpenAI dated snapshot",
			ports.Settings{Providers: []ports.ProviderConfig{openai}}, "openai", "gpt-4o-2024-08-06", ports.Usage{InputTokens: 1_000_000}, 2.5, true},
		{"built-in prices need US dollars",
			ports.Settings{Providers: []ports.ProviderConfig{anthropic}, Budget: &ports.BudgetConfig{Currency: "CHF"}},
			"anthropic", "claude-sonnet-5-5", ports.Usage{InputTokens: 1}, 0, false},
		{"a budget in US dollars keeps the built-in prices",
			ports.Settings{Providers: []ports.ProviderConfig{anthropic}, Budget: &ports.BudgetConfig{Currency: "USD"}},
			"anthropic", "claude-haiku-5-5", ports.Usage{InputTokens: 100_000}, 0.01, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, priced := cost.Compute(c.settings, c.provider, c.model, c.usage)
			if priced != c.priced || math.Abs(got-c.cost) > 1e-9 {
				t.Errorf("Compute = %v, %v; want %v, %v", got, priced, c.cost, c.priced)
			}
		})
	}
}

func TestCurrency(t *testing.T) {
	if got := cost.Currency(ports.Settings{}); got != "USD" {
		t.Errorf("no budget: %q", got)
	}
	if got := cost.Currency(ports.Settings{Budget: &ports.BudgetConfig{}}); got != "USD" {
		t.Errorf("budget without a currency: %q", got)
	}
	if got := cost.Currency(ports.Settings{Budget: &ports.BudgetConfig{Currency: "EUR"}}); got != "EUR" {
		t.Errorf("EUR budget: %q", got)
	}
}
