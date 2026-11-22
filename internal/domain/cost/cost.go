// Package cost calcule le coût de la consommation de tokens depuis la grille
// de prix de l'utilisateur, l'enregistre et surveille le budget mensuel.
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

// WarningRatio est la part du budget au-delà de laquelle il est signalé comme
// bientôt atteint.
const WarningRatio = 0.8

// IsLocal indique un fournisseur exécuté sur la machine ou le réseau local :
// déclaré comme tel, ou joint par une adresse de bouclage.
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

// Price cherche le prix d'un modèle dans la grille : la règle la plus précise
// l'emporte (nom exact, puis préfixe le plus long, puis « * » ; fournisseur
// nommé avant « * »).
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

// Compute renvoie le coût d'une consommation et s'il est connu. Un modèle
// local coûte zéro ; un modèle distant absent de la grille a un coût inconnu.
func Compute(settings ports.Settings, providerID, model string, u ports.Usage) (cost float64, priced bool) {
	for _, p := range settings.Providers {
		if p.ID == providerID && IsLocal(p) {
			return 0, true
		}
	}
	r, ok := Price(settings.Pricing, providerID, model)
	if !ok {
		return 0, false
	}
	return (float64(u.InputTokens)*r.InputPerM + float64(u.OutputTokens)*r.OutputPerM) / 1e6, true
}

// BudgetState est l'état du budget du mois.
type BudgetState string

// États possibles du budget.
const (
	BudgetNone     BudgetState = "none" // aucun budget fixé
	BudgetOK       BudgetState = "ok"
	BudgetWarning  BudgetState = "warning" // au-delà de WarningRatio
	BudgetExceeded BudgetState = "exceeded"
)

// Budget est l'état du budget du mois en cours.
type Budget struct {
	State    BudgetState
	Limit    float64
	Spent    float64
	Currency string
	Month    string // AAAA-MM
	Unpriced int    // model calls whose cost is unknown, not in Spent
}

// Tracker enregistre la consommation et alerte au dépassement du budget.
type Tracker struct {
	ledger   ports.UsageLedger
	settings func() ports.Settings
	notifier ports.Notifier // facultatif
	now      func() time.Time
	mode     ports.Incognito                 // optional: incognito anonymises the records
	isIncog  func(ports.ConversationID) bool // optional: conversations known as incognito

	mu      sync.Mutex
	alerted string // mois déjà alerté (AAAA-MM)
}

// Option règle un Tracker.
type Option func(*Tracker)

// WithClock remplace l'horloge (tests).
func WithClock(now func() time.Time) Option { return func(t *Tracker) { t.now = now } }

// WithNotifier alerte par le Notifier au dépassement du budget.
func WithNotifier(n ports.Notifier) Option { return func(t *Tracker) { t.notifier = n } }

// WithIncognito anonymises the usage recorded while incognito is on: the
// record keeps its provider, model, tokens, cost and time but no conversation
// (E15-5, ADR 0030). There is no switch: the budget needs the spending, the
// conversation is what must not be traced.
func WithIncognito(m ports.Incognito) Option { return func(t *Tracker) { t.mode = m } }

// WithIncognitoConversation also anonymises the record of a conversation
// known as incognito, including a late one from a turn cancelled when
// incognito was turned off.
func WithIncognitoConversation(is func(ports.ConversationID) bool) Option {
	return func(t *Tracker) { t.isIncog = is }
}

// NewTracker crée un Tracker. settings renvoie la configuration en vigueur.
func NewTracker(ledger ports.UsageLedger, settings func() ports.Settings, opts ...Option) (*Tracker, error) {
	if ledger == nil || settings == nil {
		return nil, errors.New("cost : registre ou configuration absents")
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

// Record enregistre la consommation d'un échange avec un modèle, puis vérifie
// le budget : la première fois qu'il est dépassé dans le mois, une alerte est
// envoyée.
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
		return fmt.Errorf("cost : %w", err)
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
	// Montants seulement : rien de sensible sur l'écran verrouillé.
	n := ports.Notification{
		Source: "budget",
		Code:   ports.NotifyBudgetExceeded,
		Params: map[string]string{"spent": formatAmount(b.Spent), "limit": formatAmount(b.Limit), "currency": b.Currency},
		Target: ports.NotificationTarget{View: "costs"},
	}
	if err := t.notifier.Notify(ctx, n); err != nil {
		return fmt.Errorf("cost : alerte de budget : %w", err)
	}
	return nil
}

// Budget renvoie l'état du budget du mois en cours.
func (t *Tracker) Budget(ctx context.Context) (Budget, error) {
	now := t.now()
	month := now.Format("2006-01")
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	totals, err := t.ledger.UsageTotals(ctx, ports.UsageQuery{Group: ports.GroupMonth, From: start, To: start.AddDate(0, 1, 0)})
	if err != nil {
		return Budget{State: BudgetNone, Month: month}, fmt.Errorf("cost : %w", err)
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

// Totals renvoie la consommation regroupée.
func (t *Tracker) Totals(ctx context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error) {
	out, err := t.ledger.UsageTotals(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("cost : %w", err)
	}
	return out, nil
}

// formatAmount writes an amount for the interface, which formats it for
// the locale: "16.00".
func formatAmount(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}
