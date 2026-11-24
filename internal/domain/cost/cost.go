// Package cost computes the cost of token consumption (reported by the
// provider, or from the user's price grid, or from the built-in list prices),
// records it and watches the monthly budget.
package cost

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// WarningRatio is the share of the budget beyond which it is reported as
// about to be reached.
const WarningRatio = 0.8

// IsLocal reports a provider running on the machine or the local network:
// declared as such, or reached through a loopback address.
func IsLocal(p ports.ProviderConfig) bool {
	if p.Local {
		return true
	}
	if p.BaseURL == "" {
		return false
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Price looks up the price of a model in the grid: the most specific rule
// wins (exact name, then longest prefix, then "*"; named provider before
// "*").
func Price(rules []ports.PriceRule, provider, model string) (ports.PriceRule, bool) {
	best, bestScore := ports.PriceRule{}, -1
	for _, r := range rules {
		if r.Provider != provider && r.Provider != "*" {
			continue
		}
		var score int
		switch {
		case r.Model == model:
			score = 1 << 20
		case r.Model == "*":
			score = 0
		case strings.HasSuffix(r.Model, "*") && strings.HasPrefix(model, strings.TrimSuffix(r.Model, "*")):
			score = len(r.Model)
		default:
			continue
		}
		score *= 2
		if r.Provider == provider {
			score++
		}
		if score > bestScore {
			best, bestScore = r, score
		}
	}
	return best, bestScore >= 0
}

// DefaultCurrency is the currency of the costs when no budget sets one: the
// one the providers bill, report and publish their prices in.
const DefaultCurrency = "USD"

// Currency is the currency of the costs: the budget's, DefaultCurrency
// otherwise.
func Currency(s ports.Settings) string {
	if s.Budget != nil && s.Budget.Currency != "" {
		return s.Budget.Currency
	}
	return DefaultCurrency
}

// Compute returns the cost of a consumption and whether it is known, from
// the first source that has it:
//
//  1. a local model costs zero;
//  2. the amount the provider reports it charged (OpenRouter);
//  3. the user's price grid;
//  4. the built-in list prices of the provider's own API (Anthropic, OpenAI).
//
// The reported amounts and the built-in prices are in US dollars: with a
// budget in another currency, only the user's grid prices a call, as there is
// no exchange rate. Otherwise the cost is unknown.
func Compute(settings ports.Settings, providerID, model string, u ports.Usage) (cost float64, priced bool) {
	var provider ports.ProviderConfig
	for _, p := range settings.Providers {
		if p.ID == providerID {
			provider = p
		}
	}
	if provider.ID != "" && IsLocal(provider) {
		return 0, true
	}
	usd := Currency(settings) == DefaultCurrency
	if u.Reported && usd {
		return u.Cost, true
	}
	r, ok := Price(settings.Pricing, providerID, model)
	if !ok && usd && provider.ID != "" {
		r, ok = builtin(provider, model, u.InputTokens)
	}
	if !ok {
		return 0, false
	}
	return apply(r, u), true
}

// apply prices a consumption: the cached input tokens at their own rate
// (the input rate when the rule has none), the rest of the input at the
// input rate.
func apply(r ports.PriceRule, u ports.Usage) float64 {
	read, write := r.CacheReadPerM, r.CacheWritePerM
	if read == 0 {
		read = r.InputPerM
	}
	if write == 0 {
		write = r.InputPerM
	}
	uncached := max(u.InputTokens-u.CacheReadTokens-u.CacheWriteTokens, 0)
	return (float64(uncached)*r.InputPerM +
		float64(u.CacheReadTokens)*read +
		float64(u.CacheWriteTokens)*write +
		float64(u.OutputTokens)*r.OutputPerM) / 1e6
}

// BudgetState is the state of the month's budget.
type BudgetState string

// Possible budget states.
const (
	BudgetNone     BudgetState = "none" // no budget set
	BudgetOK       BudgetState = "ok"
	BudgetWarning  BudgetState = "warning" // beyond WarningRatio
	BudgetExceeded BudgetState = "exceeded"
)

// Budget is the state of the current month's budget.
type Budget struct {
	State    BudgetState
	Limit    float64
	Spent    float64
	Currency string
	Month    string // YYYY-MM
	Unpriced int    // model calls whose cost is unknown, not in Spent
}

// Tracker records consumption and alerts when the budget is exceeded.
type Tracker struct {
	ledger   ports.UsageLedger
	settings func() ports.Settings
	notifier ports.Notifier // optional
	now      func() time.Time
	mode     ports.Incognito                 // optional: incognito anonymises the records
	isIncog  func(ports.ConversationID) bool // optional: conversations known as incognito

	mu      sync.Mutex
	alerted string // month already alerted (YYYY-MM)
}

// Option configures a Tracker.
type Option func(*Tracker)

// WithClock replaces the clock (tests).
func WithClock(now func() time.Time) Option { return func(t *Tracker) { t.now = now } }

// WithNotifier alerts through the Notifier when the budget is exceeded.
func WithNotifier(n ports.Notifier) Option { return func(t *Tracker) { t.notifier = n } }

// WithIncognito anonymises the usage recorded while incognito is on: the
// record keeps its provider, model, tokens, cost and time but no conversation
// (E15-5, ADR 0036). There is no switch: the budget needs the spending, the
// conversation is what must not be traced.
func WithIncognito(m ports.Incognito) Option { return func(t *Tracker) { t.mode = m } }

// WithIncognitoConversation also anonymises the record of a conversation
// known as incognito, including a late one from a turn cancelled when
// incognito was turned off.
func WithIncognitoConversation(is func(ports.ConversationID) bool) Option {
	return func(t *Tracker) { t.isIncog = is }
}

// NewTracker creates a Tracker. settings returns the configuration in force.
func NewTracker(ledger ports.UsageLedger, settings func() ports.Settings, opts ...Option) (*Tracker, error) {
	if ledger == nil || settings == nil {
		return nil, errors.New("cost: registry or settings missing")
	}
	t := &Tracker{ledger: ledger, settings: settings, now: time.Now}
	for _, o := range opts {
		o(t)
	}
	return t, nil
}

// Price computes the cost of a call from the price grid in force, as Record
// does: the cost of a local model is zero.
func (t *Tracker) Price(providerID, model string, u ports.Usage) (cost float64, priced, local bool) {
	s := t.settings()
	for _, p := range s.Providers {
		if p.ID == providerID {
			local = IsLocal(p)
		}
	}
	cost, priced = Compute(s, providerID, model, u)
	return cost, priced, local
}

// Record records the consumption of an exchange with a model, then checks
// the budget: the first time it is exceeded in the month, an alert is
// sent.
func (t *Tracker) Record(ctx context.Context, conv ports.ConversationID, providerID, model string, u ports.Usage) error {
	if u.InputTokens == 0 && u.OutputTokens == 0 {
		return nil
	}
	if (t.mode != nil && t.mode.State().Active) || (t.isIncog != nil && t.isIncog(conv)) {
		conv = ""
	}
	s := t.settings()
	c, priced := Compute(s, providerID, model, u)
	local := false
	for _, p := range s.Providers {
		if p.ID == providerID {
			local = IsLocal(p)
		}
	}
	if err := t.ledger.RecordUsage(ctx, ports.UsageRecord{
		At: t.now(), Conversation: conv, Provider: providerID, Model: model, Local: local,
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, Cost: c, Priced: priced,
	}); err != nil {
		return fmt.Errorf("cost: %w", err)
	}
	return t.checkBudget(ctx)
}

func (t *Tracker) checkBudget(ctx context.Context) error {
	b, err := t.Budget(ctx)
	if err != nil || b.State != BudgetExceeded {
		return err
	}
	t.mu.Lock()
	already := t.alerted == b.Month
	t.alerted = b.Month
	t.mu.Unlock()
	if already || t.notifier == nil {
		return nil
	}
	// Amounts only: nothing sensitive on the lock screen.
	n := ports.Notification{
		Source: "budget",
		Code:   ports.NotifyBudgetExceeded,
		Params: map[string]string{"spent": formatAmount(b.Spent), "limit": formatAmount(b.Limit), "currency": b.Currency},
		Target: ports.NotificationTarget{View: "costs"},
	}
	if err := t.notifier.Notify(ctx, n); err != nil {
		return fmt.Errorf("cost: budget alert: %w", err)
	}
	return nil
}

// Budget returns the state of the current month's budget.
func (t *Tracker) Budget(ctx context.Context) (Budget, error) {
	now := t.now()
	month := now.Format("2006-01")
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	totals, err := t.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupMonth, From: start, To: start.AddDate(0, 1, 0)})
	if err != nil {
		return Budget{State: BudgetNone, Month: month}, fmt.Errorf("cost: %w", err)
	}
	var spent float64
	var unpriced int
	for _, tot := range totals {
		spent += tot.Cost
		unpriced += tot.Unpriced
	}
	return t.budget(month, spent, unpriced), nil
}

// budget is the budget of a month given what was spent.
func (t *Tracker) budget(month string, spent float64, unpriced int) Budget {
	b := Budget{Month: month, Spent: spent, Unpriced: unpriced}
	if s := t.settings(); s.Budget != nil {
		b.Limit, b.Currency = s.Budget.MonthlyLimit, s.Budget.Currency
	}
	b.State = state(b.Limit, b.Spent)
	return b
}

// state is the budget state of an amount spent against a limit (none when
// no positive limit is set).
func state(limit, spent float64) BudgetState {
	switch {
	case limit <= 0:
		return BudgetNone
	case spent >= limit:
		return BudgetExceeded
	case spent >= limit*WarningRatio:
		return BudgetWarning
	default:
		return BudgetOK
	}
}

// Totals returns the grouped consumption.
func (t *Tracker) Totals(ctx context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error) {
	out, err := t.ledger.UsageTotals(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("cost: %w", err)
	}
	return out, nil
}

// formatAmount writes an amount for the interface, which formats it for
// the locale: "16.00".
func formatAmount(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
