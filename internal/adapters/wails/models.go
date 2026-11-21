package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

// ModelEntry is a model offered in the selector.
type ModelEntry struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Local: the model runs on this machine or the local network.
	Local bool `json:"local"`
}

// ConversationUsage is the token usage and cost of a conversation.
type ConversationUsage struct {
	Tokens int     `json:"tokens"`
	Cost   float64 `json:"cost"`
	// Currency is an ISO 4217 code (the budget's, EUR by default).
	Currency string `json:"currency"`
	// Unpriced counts exchanges whose cost is unknown (model not priced).
	Unpriced int `json:"unpriced"`
}

// UsageTotals returns grouped usage (cost.Tracker).
type UsageTotals interface {
	Totals(ctx context.Context, q ports.UsageQuery) ([]ports.UsageTotal, error)
}

// DefaultCurrency is the currency of the prices when no budget sets one.
const DefaultCurrency = "EUR"

// ModelService lists the models, changes a conversation's model and gives
// its usage.
type ModelService struct {
	sessions *session.Manager
	models   session.Models
	usage    UsageTotals
	settings func() ports.Settings
}

// NewModelService creates the service.
func NewModelService(sessions *session.Manager, models session.Models, usage UsageTotals, settings func() ports.Settings) *ModelService {
	return &ModelService{sessions: sessions, models: models, usage: usage, settings: settings}
}

func entry(m session.ModelInfo) ModelEntry {
	return ModelEntry{Provider: m.Provider, Model: m.Model.Model, Local: m.Local}
}

// List returns the models of every provider, in the settings order.
func (s *ModelService) List() []ModelEntry {
	available := s.models.Available()
	out := make([]ModelEntry, 0, len(available))
	for _, m := range available {
		out = append(out, entry(m))
	}
	return out
}

// Selection returns the model of a conversation ("" : a new one, which gets
// the default model). It returns nil when no model is configured.
func (s *ModelService) Selection(ctx context.Context, id string) (*ModelEntry, error) {
	m, ok, err := s.sessions.Selection(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(withID(err, id))
	}
	if !ok {
		return nil, nil
	}
	e := entry(m)
	return &e, nil
}

// SetModel changes the model of a conversation; the next message uses it.
func (s *ModelService) SetModel(ctx context.Context, id, provider, model string) error {
	if err := s.sessions.SetModel(ctx, ports.ConversationID(id), session.Model{Provider: provider, Model: model}); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Usage returns the tokens and cost of a conversation.
func (s *ModelService) Usage(ctx context.Context, id string) (ConversationUsage, error) {
	out := ConversationUsage{Currency: DefaultCurrency}
	if b := s.settings().Budget; b != nil && b.Currency != "" {
		out.Currency = b.Currency
	}
	totals, err := s.usage.Totals(ctx, ports.UsageQuery{Group: ports.GroupConversation})
	if err != nil {
		return out, fail(err)
	}
	for _, t := range totals {
		if t.Key == id {
			out.Tokens, out.Cost, out.Unpriced = t.InputTokens+t.OutputTokens, t.Cost, t.Unpriced
		}
	}
	return out, nil
}
