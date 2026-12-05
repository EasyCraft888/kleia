package lightmodel

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// OfferTimeout bounds the question to the toolkit: past it, the toolkit
// does not offer a light model.
const OfferTimeout = 5 * time.Second

// ToolkitInfo asks the toolkit's gateway what it serves (Toolkit.Info,
// toolkitgrpc.Client.Info): the capabilities it advertises. It needs no key.
type ToolkitInfo func(ctx context.Context, toolkit ports.ToolkitSettings) ([]ports.Capability, error)

// Offer is what the desktop knows of the toolkit's light model: whether the
// toolkit advertised it in its last Toolkit.Info answer, kept in memory
// only, for the address it was asked at. Unknown, unreachable or failed:
// it does not advertise it. Safe for concurrent use; the zero value and a
// nil Offer advertise nothing.
type Offer struct {
	info ToolkitInfo

	mu         sync.Mutex
	generation uint64
	address    string // the toolkit's base URL asked; "" before an answer
	advertises bool
}

// NewOffer creates the holder; info asks the toolkit (nil never asks).
func NewOffer(info ToolkitInfo) *Offer {
	return &Offer{info: info}
}

// Refresh asks the toolkit at toolkit's address whether it advertises the
// light model, bounded to OfferTimeout, and keeps the answer. A refresh
// started later wins over one still waiting. The composition root calls it
// in the background at start and after the toolkit's address is saved.
func (offer *Offer) Refresh(ctx context.Context, toolkit ports.ToolkitSettings) {
	if offer == nil || offer.info == nil {
		return
	}
	offer.mu.Lock()
	offer.generation++
	generation := offer.generation
	offer.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, OfferTimeout)
	defer cancel()
	capabilities, err := offer.info(ctx, toolkit)
	advertises := err == nil && slices.Contains(capabilities, ports.CapabilityLightModel)
	if err != nil {
		code := errcode.Internal
		if coded, ok := errcode.As(err); ok {
			code = coded.Code
		}
		slog.Debug("light model: the toolkit was not asked", "kind", ports.KleiaToolkit, "code", string(code))
	}
	offer.mu.Lock()
	defer offer.mu.Unlock()
	if generation != offer.generation {
		return
	}
	offer.address, offer.advertises = toolkit.BaseURL(), advertises
}

// Advertises tells whether the toolkit at toolkit's address advertised the
// light model in its last answer.
func (offer *Offer) Advertises(toolkit ports.ToolkitSettings) bool {
	if offer == nil {
		return false
	}
	offer.mu.Lock()
	defer offer.mu.Unlock()
	return offer.advertises && offer.address == toolkit.BaseURL()
}
