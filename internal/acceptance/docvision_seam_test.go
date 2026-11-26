package acceptance_test

import (
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/docvision"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-6 seam: the only place the steps reach what E38-6 creates, the vision
// module of internal/adapters/docvision. Until it exists, newVisionRouter
// returns an error and every vision scenario fails on it. The
// implementation replaces the body below, and only it, with the router of
// this table over the vision module:
//
//	routes := make(docrouter.Table, len(table))
//	for t, ids := range table {
//		routes[ports.DocumentType(t)] = ids
//	}
//	return docrouter.New(routes, docvision.Module(docvision.Options{
//		Config: func() docvision.Config { return docvision.Config{CapabilityChoice: o.Config()} },
//		LLM:    o.LLM, Ledger: o.Ledger, Price: o.Price, Now: o.Now,
//		// and whatever tells the module the providers of the settings
//		// (o.Settings): Local of the usage record, settings.unknown_provider.
//	}))
//
// (a nil *Router with an error must come back as a nil interface). Nothing
// else in the steps names the package.

// visionOptions are what the scenarios give the vision module: the
// docvision.Options of the framing, and the settings it reads its
// providers from.
type visionOptions struct {
	// Config is the user's choice of provider and model for the module;
	// the zero value: none.
	Config func() ports.CapabilityChoice
	// Settings are the current settings: their providers (local or remote,
	// declared or not) and their price grid.
	Settings func() ports.Settings
	// LLM is the model of a provider of the settings, as catalog.LLM gives
	// it: catalog.ErrUnknownProvider for a provider the settings lack.
	LLM    func(providerID, model string) (ports.LLM, error)
	Ledger ports.UsageLedger
	// Price is cost.Compute over the current settings.
	Price func(providerID, model string, u ports.Usage) (float64, bool)
	Now   func() time.Time
}

// newVisionRouter is the router of this table (document type → the ids of
// its modules, in order) over the vision module "vision".
func newVisionRouter(table map[string][]string, o visionOptions) (ports.TextExtractor, error) {
	routes := make(docrouter.Table, len(table))
	for t, ids := range table {
		routes[ports.DocumentType(t)] = ids
	}
	r, err := docrouter.New(routes, docvision.Module(docvision.Options{
		Config:   func() docvision.Config { return docvision.Config{CapabilityChoice: o.Config()} },
		Settings: o.Settings,
		LLM:      o.LLM, Ledger: o.Ledger, Price: o.Price, Now: o.Now,
	}))
	if err != nil {
		return nil, err
	}
	return r, nil
}
