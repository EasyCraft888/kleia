package wails

import (
	"context"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// CostSummary is the costs screen of a month. The backend sends numbers and
// a currency; the frontend formats them for the locale.
type CostSummary struct {
	Month    string  `json:"month"` // YYYY-MM
	Today    string  `json:"today"` // YYYY-MM-DD
	Currency string  `json:"currency"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
	// Budget is set on the current month only.
	Budget        *CostBudget        `json:"budget,omitempty"`
	Days          []CostDay          `json:"days"`
	Providers     []CostProvider     `json:"providers"`
	Conversations []CostConversation `json:"conversations"`
}

// CostBudget is the budget state of the current month.
type CostBudget struct {
	State    string  `json:"state"` // none, ok, warning, exceeded
	Limit    float64 `json:"limit"`
	Spent    float64 `json:"spent"`
	Unpriced int     `json:"unpriced"`
}

// CostDay is the cost of a day.
type CostDay struct {
	Day      string  `json:"day"` // YYYY-MM-DD
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
}

// CostProvider is the usage of a provider over the month.
type CostProvider struct {
	Provider string  `json:"provider"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
}

// CostConversation is the usage of a conversation over the month.
type CostConversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Deleted: the conversation is no longer in the store.
	Deleted bool `json:"deleted"`
	// Incognito: usage recorded without a conversation while incognito was
	// on, grouped in one line (ID and Title empty, E15-5).
	Incognito bool        `json:"incognito"`
	Tokens    int         `json:"tokens"`
	Cost      float64     `json:"cost"`
	Unpriced  int         `json:"unpriced"`
	Models    []CostModel `json:"models"` // by decreasing cost
}

// CostModel is the usage of a model within a conversation.
type CostModel struct {
	Provider string  `json:"provider"`
	Model    string  `json:"model"`
	Tokens   int     `json:"tokens"`
	Cost     float64 `json:"cost"`
	Unpriced int     `json:"unpriced"`
}

// CostService gives the costs screen.
type CostService struct {
	gated
	tracker       *cost.Tracker
	conversations ports.ConversationStore
	settings      func() ports.Settings
}

// NewCostService creates the service.
func NewCostService(tracker *cost.Tracker, conversations ports.ConversationStore, settings func() ports.Settings) *CostService {
	return &CostService{tracker: tracker, conversations: conversations, settings: settings}
}

// Summary returns the costs of a month written YYYY-MM ("": the current
// month).
func (s *CostService) Summary(ctx context.Context, month string) (CostSummary, error) {
	if err := s.closed(); err != nil {
		return CostSummary{}, err
	}
	var at time.Time
	if month != "" {
		var err error
		if at, err = time.Parse("2006-01", month); err != nil {
			return CostSummary{}, fail(errcode.Wrap(errcode.CostsInvalidMonth, err, "month", month))
		}
	}
	sum, err := s.tracker.Summary(ctx, at)
	if err != nil {
		return CostSummary{}, fail(err)
	}
	titles, err := s.titles(ctx)
	if err != nil {
		return CostSummary{}, fail(err)
	}
	out := CostSummary{
		Month: sum.Month, Today: sum.Today, Currency: currency(s.settings()),
		Tokens: sum.Tokens, Cost: sum.Cost, Unpriced: sum.Unpriced,
		Days:          make([]CostDay, 0, len(sum.Days)),
		Providers:     make([]CostProvider, 0, len(sum.Providers)),
		Conversations: make([]CostConversation, 0, len(sum.Conversations)),
	}
	if b := sum.Budget; b != nil {
		out.Budget = &CostBudget{State: string(b.State), Limit: b.Limit, Spent: b.Spent, Unpriced: b.Unpriced}
	}
	for _, d := range sum.Days {
		out.Days = append(out.Days, CostDay{Day: d.Day, Cost: d.Cost, Unpriced: d.Unpriced})
	}
	for _, p := range sum.Providers {
		out.Providers = append(out.Providers, CostProvider{Provider: p.Provider, Tokens: p.Tokens, Cost: p.Cost, Unpriced: p.Unpriced})
	}
	for _, c := range sum.Conversations {
		title, found := titles[c.ID]
		row := CostConversation{
			ID: string(c.ID), Title: title, Deleted: !found,
			Tokens: c.Tokens, Cost: c.Cost, Unpriced: c.Unpriced,
			Models: make([]CostModel, 0, len(c.Models)),
		}
		if c.ID == "" {
			row.ID, row.Title, row.Deleted, row.Incognito = "", "", false, true
		}
		for _, m := range c.Models {
			row.Models = append(row.Models, CostModel{
				Provider: m.Provider, Model: m.Model, Tokens: m.Tokens, Cost: m.Cost, Unpriced: m.Unpriced,
			})
		}
		out.Conversations = append(out.Conversations, row)
	}
	return out, nil
}

// titles maps every stored conversation to its title.
func (s *CostService) titles(ctx context.Context) (map[ports.ConversationID]string, error) {
	list, err := s.conversations.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("costs: %w", err)
	}
	out := make(map[ports.ConversationID]string, len(list))
	for _, c := range list {
		out[c.ID] = c.Title
	}
	return out, nil
}

// currency is the currency of the amounts: the budget's, EUR by default.
func currency(s ports.Settings) string {
	if b := s.Budget; b != nil && b.Currency != "" {
		return b.Currency
	}
	return DefaultCurrency
}
