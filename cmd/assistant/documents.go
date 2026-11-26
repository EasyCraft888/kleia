package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"sync/atomic"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/mistralocr"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// documentModules are the modules of document analysis registered next to
// the embedded reader and the vision module: Mistral OCR (E38-7) and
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

// documentAnalysis is the router of document analysis (E38-4) every reader
// of documents asks, rebuilt from the routing table of the settings at
// start and on every change (E38-9), over the modules registered at build
// time.
type documentAnalysis struct {
	modules  []docrouter.Module
	registry []wails.DocumentModule
	router   atomic.Pointer[docrouter.Router]
}

var _ ports.TextExtractor = (*documentAnalysis)(nil)

// newDocumentAnalysis registers the modules — the embedded reader, ready,
// and the extra modules (vision, Mistral OCR, docling) — and builds the
// router of the settings s.
//
// The extras are registered remote whatever their address: until each has
// its own configuration (which would let ports.LeavesMachine tell a local
// address from a remote one), the router runs them only once the user
// consented (docrouter.Module.Remote, ADR 0057). With an empty
// configuration they are shown not configured.
func newDocumentAnalysis(s ports.Settings, embedded ports.TextExtractor, extra ...docrouter.Module) (*documentAnalysis, error) {
	d := &documentAnalysis{modules: []docrouter.Module{docrouter.Embedded(embedded)}}
	d.registry = []wails.DocumentModule{{ID: docrouter.EmbeddedModule, State: wails.DocumentModuleReady}}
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

// apply rebuilds the router from the table of s. An id of the table that
// is no registered module is dropped from its type (docrouter.FromSettings)
// and named in one warning; only modules registered wrong fail.
func (d *documentAnalysis) apply(s ports.Settings) error {
	r, dropped, err := docrouter.FromSettings(s.Documents, d.modules...)
	if err != nil {
		return fmt.Errorf("document analysis: %w", err)
	}
	if len(dropped) > 0 {
		slog.Warn("document analysis: the routing table names unknown modules, left out", "modules", dropped)
	}
	d.router.Store(r)
	return nil
}

// settingsSaved is apply for the services that save the settings.
func (d *documentAnalysis) settingsSaved(s ports.Settings) {
	if err := d.apply(s); err != nil {
		log.Printf("%v", err)
	}
}

// Extract reads the document through the current router.
func (d *documentAnalysis) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return d.router.Load().Extract(ctx, data, mediaType) //nolint:wrapcheck // the router's coded error, as is
}

// service is the Documents section of the settings, on the module registry.
func (d *documentAnalysis) service(store wails.SettingsStore) *wails.DocumentsService {
	return wails.NewDocumentsService(wails.DocumentsDeps{
		Store:   store,
		Modules: func() []wails.DocumentModule { return d.registry },
		Applied: d.settingsSaved,
	})
}
