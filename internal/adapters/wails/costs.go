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
func (service *CostService) Summary(ctx context.Context, month string) (CostSummary, error) {
	var monthStart time.Time
	if month != "" {
		var err error
		if monthStart, err = time.Parse("2006-01", month); err != nil {
			return CostSummary{}, fail(errcode.Wrap(errcode.CostsInvalidMonth, err, "month", month))
		}
	}
	sum, err := service.tracker.Summary(ctx, monthStart)
	if err != nil {
		return CostSummary{}, fail(err)
	}
	titles, err := service.titles(ctx)
	if err != nil {
		return CostSummary{}, fail(err)
	}
	out := CostSummary{
		Month: sum.Month, Today: sum.Today, Currency: currency(service.settings()),
		Tokens: sum.Tokens, Cost: sum.Cost, Unpriced: sum.Unpriced,
		Days:          make([]CostDay, 0, len(sum.Days)),
		Providers:     make([]CostProvider, 0, len(sum.Providers)),
		Conversations: make([]CostConversation, 0, len(sum.Conversations)),
	}
	if budget := sum.Budget; budget != nil {
		out.Budget = &CostBudget{State: string(budget.State), Limit: budget.Limit, Spent: budget.Spent, Unpriced: budget.Unpriced}
	}
	for _, day := range sum.Days {
		out.Days = append(out.Days, CostDay{Day: day.Day, Cost: day.Cost, Unpriced: day.Unpriced})
	}
	for _, provider := range sum.Providers {
		out.Providers = append(out.Providers, CostProvider{Provider: provider.Provider, Tokens: provider.Tokens, Cost: provider.Cost, Unpriced: provider.Unpriced})
	}
	for _, conversation := range sum.Conversations {
		title, found := titles[conversation.ID]
		row := CostConversation{
			ID: string(conversation.ID), Title: title, Deleted: !found,
			Tokens: conversation.Tokens, Cost: conversation.Cost, Unpriced: conversation.Unpriced,
			Models: make([]CostModel, 0, len(conversation.Models)),
		}
		if conversation.ID == "" {
			row.ID, row.Title, row.Deleted, row.Incognito = "", "", false, true
		}
		for _, model := range conversation.Models {
			row.Models = append(row.Models, CostModel{
				Provider: model.Provider, Model: model.Model, Tokens: model.Tokens, Cost: model.Cost, Unpriced: model.Unpriced,
			})
		}
		out.Conversations = append(out.Conversations, row)
	}
	return out, nil
}

// titles maps every stored conversation to its title.
func (service *CostService) titles(ctx context.Context) (map[ports.ConversationID]string, error) {
	list, err := service.conversations.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("costs: %w", err)
	}
	out := make(map[ports.ConversationID]string, len(list))
	for _, summary := range list {
		out[summary.ID] = summary.Title
	}
	return out, nil
}

// currency is the currency of the amounts: the budget's, USD by default.
func currency(settings ports.Settings) string {
	if budget := settings.Budget; budget != nil && budget.Currency != "" {
		return budget.Currency
	}
	return DefaultCurrency
}
