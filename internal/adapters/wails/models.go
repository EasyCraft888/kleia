package wails

import (
	"context"
	"sync"

	"github.com/easycraft/kleia/internal/domain/cost"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
)

// ModelEntry is a model offered in the selector.
type ModelEntry struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Local: the model runs on this machine or the local network.
	Local bool `json:"local"`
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
	// Currency is an ISO 4217 code (the budget's, USD by default).
	Currency string `json:"currency"`
	// Unpriced counts exchanges whose cost is unknown (model not priced).
	Unpriced int `json:"unpriced"`
}

// UsageTotals returns grouped usage (cost.Tracker).
type UsageTotals interface {
	Totals(ctx context.Context, query ports.UsageQuery) ([]ports.UsageTotal, error)
}

// DefaultCurrency is the currency of the costs when no budget sets one.
const DefaultCurrency = cost.DefaultCurrency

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

func entry(model session.ModelInfo) ModelEntry {
	capabilities := ModelCapabilities{Reads: []string{}, MaxImageBytes: model.Capabilities.MaxImageBytes, MaxImages: model.Capabilities.MaxImages}
	for _, kind := range model.Capabilities.NativeKinds() {
		capabilities.Reads = append(capabilities.Reads, string(kind))
	}
	return ModelEntry{Provider: model.Provider, Model: model.Model.Model, Local: model.Local, Capabilities: capabilities}
}

// List returns the models of every provider, in the settings order, with
// their capabilities: a server not asked yet is asked first (once per
// provider configuration while it answers).
func (service *ModelService) List(ctx context.Context) []ModelEntry {
	service.discover(ctx)
	available := service.models.Available()
	out := make([]ModelEntry, 0, len(available))
	for _, model := range available {
		out = append(out, entry(model))
	}
	return out
}

// discover asks the servers about their models, together.
func (service *ModelService) discover(ctx context.Context) {
	var wg sync.WaitGroup
	for _, model := range service.models.Available() {
		wg.Go(func() { service.models.Discover(ctx, model.Model) })
	}
	wg.Wait()
}

// Selection returns the model of a conversation ("" : a new one, which gets
// the default model), with its capabilities once its server has been asked.
// It returns nil when no model is configured.
func (service *ModelService) Selection(ctx context.Context, id string) (*ModelEntry, error) {
	selected, ok, err := service.sessions.Selection(ctx, ports.ConversationID(id))
	if err != nil {
		return nil, fail(withID(err, id))
	}
	if !ok {
		return nil, nil
	}
	// Its capabilities as discovered (cached after the first time).
	service.models.Discover(ctx, selected.Model)
	for _, model := range service.models.Available() {
		if model.Model == selected.Model {
			selected = model
		}
	}
	described := entry(selected)
	return &described, nil
}

// SetModel changes the model of a conversation; the next message uses it.
func (service *ModelService) SetModel(ctx context.Context, id, provider, model string) error {
	if err := service.sessions.SetModel(ctx, ports.ConversationID(id), session.Model{Provider: provider, Model: model}); err != nil {
		return fail(withID(err, id))
	}
	return nil
}

// Usage returns the tokens and cost of a conversation.
func (service *ModelService) Usage(ctx context.Context, id string) (ConversationUsage, error) {
	out := ConversationUsage{Currency: currency(service.settings())}
	totals, err := service.usage.Totals(ctx, ports.UsageQuery{Group: ports.GroupConversation})
	if err != nil {
		return out, fail(err)
	}
	for _, total := range totals {
		if total.Key == id {
			out.Tokens, out.Cost, out.Unpriced = total.InputTokens+total.OutputTokens, total.Cost, total.Unpriced
		}
	}
	return out, nil
}
