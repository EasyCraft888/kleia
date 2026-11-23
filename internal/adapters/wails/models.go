package wails

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

// ModelEntry is a model offered in the selector.
type ModelEntry struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Local: the model runs on this machine or the local network.
	Local bool `json:"local"`
	// Sandboxed: the model runs in a process that cannot open a connection
	// of its own (ADR 0041).
	Sandboxed bool `json:"sandboxed"`
	// Capabilities: what the model reads natively (E17-3).
	Capabilities ModelCapabilities `json:"capabilities"`
}

// ModelCapabilities are the attachments a model reads natively and their
// limits, when known.
type ModelCapabilities struct {
	// Reads lists the attachment kinds read natively: "image", "pdf".
	Reads []string `json:"reads"`
	// MaxImageBytes is the size limit of one image; 0: unknown.
	MaxImageBytes int64 `json:"maxImageBytes"`
	// MaxImages is the number of images per request; 0: unknown.
	MaxImages int `json:"maxImages"`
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
	caps := ModelCapabilities{Reads: []string{}, MaxImageBytes: m.Capabilities.MaxImageBytes, MaxImages: m.Capabilities.MaxImages}
	for _, k := range m.Capabilities.NativeKinds() {
		caps.Reads = append(caps.Reads, string(k))
	}
	return ModelEntry{Provider: m.Provider, Model: m.Model.Model, Local: m.Local, Capabilities: caps}
}

// List returns the models of every provider, in the settings order, with
// their capabilities: a server not asked yet is asked first (once per
// provider configuration while it answers).
func (s *ModelService) List(ctx context.Context) []ModelEntry {
	s.discover(ctx)
	available := s.models.Available()
	out := make([]ModelEntry, 0, len(available))
	for _, m := range available {
		out = append(out, s.mark(entry(m)))
	}
	return out
}

// discover asks the servers about their models, together.
func (s *ModelService) discover(ctx context.Context) {
	var wg sync.WaitGroup
	for _, m := range s.models.Available() {
		wg.Go(func() { s.models.Discover(ctx, m.Model) })
	}
	wg.Wait()
}

// Selection returns the model of a conversation ("" : a new one, which gets
// the default model), with its capabilities once its server has been asked.
// It returns nil when no model is configured.
func (s *ModelService) Selection(ctx context.Context, id string) (*ModelEntry, error) {
	m, ok, err := s.sessions.Selection(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(withID(err, id))
	}
	if !ok {
		return nil, nil
	}
	// Its capabilities as discovered (cached after the first time).
	s.models.Discover(ctx, m.Model)
	for _, a := range s.models.Available() {
		if a.Model == m.Model {
			m = a
		}
	}
	e := s.mark(entry(m))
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
	out := ConversationUsage{Currency: currency(s.settings())}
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

// mark sets what comes from the provider's configuration.
func (s *ModelService) mark(e ModelEntry) ModelEntry {
	for _, p := range s.settings().Providers {
		if p.ID == e.Provider {
			e.Sandboxed = p.Kind == "sandboxed"
		}
	}
	return e
}
