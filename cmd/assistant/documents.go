package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"slices"
	"sync/atomic"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/mistralocr"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// documentModules are the modules of document analysis registered next to
// the vision module: Mistral OCR (E38-7) and
// docling (E38-8). Their configuration is empty until their own settings
// form exists.
func documentModules(settings func() ports.Settings, secrets ports.Secrets, ledger ports.UsageLedger) []docrouter.Module {
	return []docrouter.Module{mistralocr.Module(mistralocr.Options{
		Config: func() mistralocr.Config { return mistralocr.Config{} },
		Provider: func(id string) (ports.ProviderConfig, bool) {
			for _, p := range settings().Providers {
				if p.ID == id {
					return p, true
				}
			}
			return ports.ProviderConfig{}, false
		},
		Secrets: secrets,
		Ledger:  ledger,
	}), docling.Module(docling.Options{
		Config:  func() docling.Config { return docling.Config{} },
		Secrets: secrets,
	})}
}

// documentToolkit builds the module "kleia_toolkit" (E38-5, ADR 0065,
// 0084) of a toolkit endpoint: the documents read by the toolkit's
// gateway over gRPC through an upload and a job, remote only when they
// leave the machine.
func documentToolkit(c *toolkitgrpc.Client) func(ports.ToolkitSettings) docrouter.Module {
	return c.DocumentModule
}

// documentAnalysis is the router of document analysis (E38-4) every reader
// of documents asks, rebuilt from the routing table of the settings at
// start and on every change (E38-9), over the modules registered at build
// time and the toolkit's module, built from the settings' toolkit endpoint
// on every change (E38-5).
type documentAnalysis struct {
	modules  []docrouter.Module
	registry []wails.DocumentModule
	// toolkit builds the module "kleia_toolkit" of an endpoint; nil: none.
	toolkit func(ports.ToolkitSettings) docrouter.Module
	state   atomic.Pointer[documentState]
}

// documentState is the router of the settings last applied and the module
// registry it was built over: swapped together, the section and the
// router never disagree on a module's remote flag.
type documentState struct {
	router   *docrouter.Router
	registry []wails.DocumentModule
}

var _ ports.TextExtractor = (*documentAnalysis)(nil)

// newDocumentAnalysis registers the modules — the extra modules (vision,
// Mistral OCR, docling) and the toolkit's module when toolkit is not nil —
// and builds the router of the settings s. Kleia embeds no reader
// (E38-18): with no table, no type has a module.
//
// The extras are registered remote whatever their address: until each has
// its own configuration (which would let ports.LeavesMachine tell a local
// address from a remote one), the router runs them only once the user
// consented (docrouter.Module.Remote, ADR 0057). With an empty
// configuration they are shown not configured. The toolkit's module has
// its endpoint (Settings.Toolkit, ADR 0065): it is built again from the
// settings on every change, remote only off loopback and not trusted, and
// always ready (an empty URL is the default one).
func newDocumentAnalysis(s ports.Settings, toolkit func(ports.ToolkitSettings) docrouter.Module, extra ...docrouter.Module) (*documentAnalysis, error) {
	d := &documentAnalysis{toolkit: toolkit}
	for _, m := range extra {
		m.Remote = true
		d.modules = append(d.modules, m)
		// The section shows each module with the remote flag the router
		// gates on: the two never disagree.
		d.registry = append(d.registry, wails.DocumentModule{ID: m.ID, Remote: m.Remote, State: wails.DocumentModuleNotConfigured})
	}
	if err := d.apply(s); err != nil {
		return nil, err
	}
	return d, nil
}

// apply rebuilds the router from the table of s, over the toolkit's module
// of s.Toolkit. An id of the table that is no registered module (the
// "embedded" reader E38-18 removed, a typo) is dropped from its type
// (docrouter.FromSettings) and named in one warning; only modules
// registered wrong fail.
func (d *documentAnalysis) apply(s ports.Settings) error {
	modules, registry := d.modules, d.registry
	if d.toolkit != nil {
		m := d.toolkit(s.Toolkit)
		modules = append(slices.Clone(modules), m)
		registry = append(slices.Clone(registry), wails.DocumentModule{ID: m.ID, Remote: m.Remote, State: wails.DocumentModuleReady})
	}
	r, dropped, err := docrouter.FromSettings(s.Documents, modules...)
	if err != nil {
		return fmt.Errorf("document analysis: %w", err)
	}
	if len(dropped) > 0 {
		slog.Warn("document analysis: the routing table names unknown modules, left out", "modules", dropped)
	}
	d.state.Store(&documentState{router: r, registry: registry})
	return nil
}

// modulesNow is the module registry of the settings last applied.
func (d *documentAnalysis) modulesNow() []wails.DocumentModule { return d.state.Load().registry }

// settingsSaved is apply for the services that save the settings.
func (d *documentAnalysis) settingsSaved(s ports.Settings) {
	if err := d.apply(s); err != nil {
		log.Printf("%v", err)
	}
}

// Extract reads the document through the current router.
func (d *documentAnalysis) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return d.state.Load().router.Extract(ctx, data, mediaType) //nolint:wrapcheck // the router's coded error, as is
}

// service is the Documents section of the settings, on the module registry;
// then, if set, follows each save once the router is rebuilt (the indexer
// retries the documents it could not index, ADR 0066).
func (d *documentAnalysis) service(store wails.SettingsStore, then func(ports.Settings)) *wails.DocumentsService {
	return wails.NewDocumentsService(wails.DocumentsDeps{
		Store:   store,
		Modules: d.modulesNow,
		Applied: func(s ports.Settings) {
			d.settingsSaved(s)
			if then != nil {
				then(s)
			}
		},
	})
}
