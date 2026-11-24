package cost

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// PricesAsOf is the day the built-in prices were read from the providers'
// pricing pages. Prices change: the user's grid overrides them.
const PricesAsOf = "2026-11-24"

// rates are list prices in US dollars per million tokens.
type rates struct {
	in, cacheWrite, cacheRead, out float64
}

// builtinPrice is the public list price of one model on the provider's own
// API. Above, when set, is the prompt size (all input tokens) beyond which a
// request is billed at long instead.
type builtinPrice struct {
	model string
	rates
	above int
	long  rates
}

// anthropicPrices are the Claude API prices, standard tier, global routing,
// 5-minute cache writes (the ones Kleia makes).
// Source: https://platform.claude.com/docs/en/about-claude/pricing
var anthropicPrices = []builtinPrice{
	{model: "claude-fable-5-2", rates: rates{8, 10, 0.20, 40}},
	{model: "claude-mythos-5-2", rates: rates{8, 10, 0.20, 40}},
	{model: "claude-fable-5-1", rates: rates{10, 12.50, 0.25, 50}},
	{model: "claude-mythos-5-1", rates: rates{10, 12.50, 0.25, 50}},
	{model: "claude-fable-5", rates: rates{10, 12.50, 1, 50}},
	{model: "claude-mythos-5", rates: rates{10, 12.50, 1, 50}},
	{model: "claude-opus-5-5", rates: rates{4, 5, 0.20, 20}},
	{model: "claude-opus-5", rates: rates{5, 6.25, 0.50, 25}},
	{model: "claude-opus-4-8", rates: rates{5, 6.25, 0.50, 25}},
	{model: "claude-opus-4-7", rates: rates{5, 6.25, 0.50, 25}},
	{model: "claude-opus-4-6", rates: rates{5, 6.25, 0.50, 25}},
	{model: "claude-opus-4-5", rates: rates{5, 6.25, 0.50, 25}},
	{model: "claude-sonnet-5-5", rates: rates{2, 2.50, 0.10, 10}},
	{model: "claude-sonnet-5", rates: rates{2, 2.50, 0.20, 10}},
	{model: "claude-sonnet-4-6", rates: rates{3, 3.75, 0.30, 15}},
	{model: "claude-sonnet-4-5", rates: rates{3, 3.75, 0.30, 15}},
	{model: "claude-haiku-5-5", rates: rates{0.10, 0.125, 0.01, 0.50}, above: 100_000, long: rates{0.50, 0.625, 0.05, 2.50}},
	{model: "claude-haiku-4-5", rates: rates{1, 1.25, 0.10, 5}},
}

// openAIPrices are the OpenAI API prices, standard tier, for prompts up to
// 272K tokens; OpenAI has no cache write charge, and the models without a
// cached input price bill cached tokens as input.
// Source: https://developers.openai.com/api/docs/pricing
var openAIPrices = []builtinPrice{
	{model: "gpt-6.2-astra", rates: rates{8, 8, 0.40, 40}},
	{model: "gpt-6.2-sol", rates: rates{2, 2, 0.10, 10}},
	{model: "gpt-6-astra", rates: rates{10, 10, 1, 50}},
	{model: "gpt-6.1-sol", rates: rates{2, 2, 0.10, 10}},
	{model: "gpt-6.1-terra", rates: rates{1, 1, 0.05, 5}},
	{model: "gpt-6-luna", rates: rates{0.10, 0.10, 0.01, 0.50}},
	{model: "gpt-6-sol", rates: rates{2, 2, 0.20, 10}},
	{model: "gpt-5.6-sol", rates: rates{4, 4, 0.40, 20}},
	{model: "gpt-5.6-terra", rates: rates{2, 2, 0.20, 12}},
	{model: "gpt-5.6-luna", rates: rates{0.20, 0.20, 0.02, 1.20}},
	{model: "gpt-5.5", rates: rates{5, 5, 0.50, 30}},
	{model: "gpt-5.5-pro", rates: rates{30, 30, 30, 180}},
	{model: "gpt-5.4", rates: rates{2.50, 2.50, 0.25, 15}},
	{model: "gpt-5.4-pro", rates: rates{30, 30, 30, 180}},
	{model: "gpt-5.4-mini", rates: rates{0.75, 0.75, 0.075, 4.50}},
	{model: "gpt-5.4-nano", rates: rates{0.20, 0.20, 0.02, 1.25}},
	{model: "gpt-5.2", rates: rates{1.75, 1.75, 0.175, 14}},
	{model: "gpt-5.2-pro", rates: rates{21, 21, 21, 168}},
	{model: "gpt-5.1", rates: rates{1.25, 1.25, 0.125, 10}},
	{model: "gpt-5", rates: rates{1.25, 1.25, 0.125, 10}},
	{model: "gpt-5-mini", rates: rates{0.25, 0.25, 0.025, 2}},
	{model: "gpt-5-nano", rates: rates{0.05, 0.05, 0.005, 0.40}},
	{model: "gpt-5-pro", rates: rates{15, 15, 15, 120}},
	{model: "gpt-4.1", rates: rates{2, 2, 0.50, 8}},
	{model: "gpt-4.1-mini", rates: rates{0.40, 0.40, 0.10, 1.60}},
	{model: "gpt-4o", rates: rates{2.50, 2.50, 1.25, 10}},
	{model: "gpt-4o-mini", rates: rates{0.15, 0.15, 0.075, 0.60}},
	{model: "o3-pro", rates: rates{20, 20, 20, 80}},
	{model: "o3", rates: rates{2, 2, 0.50, 8}},
}

// snapshot is the dated suffix of a pinned model version
// (claude-sonnet-4-5-20250929, gpt-4o-2024-08-06).
var snapshot = regexp.MustCompile(`^-(\d{8}|\d{4}-\d{2}-\d{2})$`)

// builtin returns the list price of a model on a provider's own API, in US
// dollars: the provider is reached at its public address. A model is matched
// by its exact name or a dated snapshot of it, never by prefix: a variant
// absent from the list keeps an unknown cost rather than a wrong one.
func builtin(p ports.ProviderConfig, model string, inputTokens int) (ports.PriceRule, bool) {
	var table []builtinPrice
	switch {
	case p.Kind == "anthropic" && publicHost(p.BaseURL, "api.anthropic.com"):
		table = anthropicPrices
	case p.Kind == "openai" && publicHost(p.BaseURL, "api.openai.com"):
		table = openAIPrices
	default:
		return ports.PriceRule{}, false
	}
	for _, b := range table {
		rest, ok := strings.CutPrefix(model, b.model)
		if !ok || (rest != "" && !snapshot.MatchString(rest)) {
			continue
		}
		r := b.rates
		if b.above > 0 && inputTokens > b.above {
			r = b.long
		}
		return ports.PriceRule{
			Provider: p.ID, Model: model,
			InputPerM: r.in, OutputPerM: r.out, CacheReadPerM: r.cacheRead, CacheWritePerM: r.cacheWrite,
		}, true
	}
	return ports.PriceRule{}, false
}

// publicHost reports a base URL left empty (the adapter's default) or on
// the provider's public host.
func publicHost(baseURL, host string) bool {
	if baseURL == "" {
		return true
	}
	u, err := url.Parse(baseURL)
	return err == nil && strings.EqualFold(u.Hostname(), host)
}
