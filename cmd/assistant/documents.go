package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"sync/atomic"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// documentToolkit builds the module "kleia_toolkit" (E38-5, ADR 0065,
// 0084) of a toolkit endpoint: the documents read by the toolkit's
// gateway over gRPC through an upload and a job, remote only when they
// leave the machine.
func documentToolkit(client *toolkitgrpc.Client) func(ports.ToolkitSettings) docrouter.Module {
	return client.DocumentModule
}

// documentAnalysis is the router of document analysis (E38-4) every reader
// of documents asks, rebuilt from the routing table of the settings at
// start and on every change (E38-9), over the toolkit's module, the only
// one (ADR 0086), built from the settings' toolkit endpoint on every
// change (E38-5).
type documentAnalysis struct {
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

// newDocumentAnalysis builds the router of the settings over the toolkit's
// module, when toolkit is not nil. Kleia embeds no reader (E38-18): with
// no table, no type has a module.
//
// The toolkit's module has its endpoint (Settings.Toolkit, ADR 0065): it
// is built again from the settings on every change, remote only off
// loopback and not trusted, and always ready (an empty URL is the default
// one). Remote, the router runs it only once the user consented
// (docrouter.Module.Remote, ADR 0057).
func newDocumentAnalysis(settings ports.Settings, toolkit func(ports.ToolkitSettings) docrouter.Module) (*documentAnalysis, error) {
	analysis := &documentAnalysis{toolkit: toolkit}
	if err := analysis.apply(settings); err != nil {
		return nil, err
	}
	return analysis, nil
}

// apply rebuilds the router from the table of settings, over the toolkit's
// module of settings.Toolkit. An id of the table that is no registered
// module (a reader ADR 0086 removed, a typo) is dropped from its type
// (docrouter.FromSettings) and named in one warning; only modules
// registered wrong fail.
func (analysis *documentAnalysis) apply(settings ports.Settings) error {
	var (
		modules  []docrouter.Module
		registry []wails.DocumentModule
	)
	if analysis.toolkit != nil {
		module := analysis.toolkit(settings.Toolkit)
		modules = append(modules, module)
		// The section shows the module with the remote flag the router
		// gates on: the two never disagree.
		registry = append(registry, wails.DocumentModule{ID: module.ID, Remote: module.Remote, State: wails.DocumentModuleReady})
	}
	router, dropped, err := docrouter.FromSettings(settings.Documents, modules...)
	if err != nil {
		return fmt.Errorf("document analysis: %w", err)
	}
	if len(dropped) > 0 {
		slog.Warn("document analysis: the routing table names unknown modules, left out", "modules", dropped)
	}
	analysis.state.Store(&documentState{router: router, registry: registry})
	return nil
}

// modulesNow is the module registry of the settings last applied.
func (analysis *documentAnalysis) modulesNow() []wails.DocumentModule {
	return analysis.state.Load().registry
}

// settingsSaved is apply for the services that save the settings.
func (analysis *documentAnalysis) settingsSaved(settings ports.Settings) {
	if err := analysis.apply(settings); err != nil {
		log.Printf("%v", err)
	}
}

// Extract reads the document through the current router.
func (analysis *documentAnalysis) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return analysis.state.Load().router.Extract(ctx, data, mediaType) //nolint:wrapcheck // the router's coded error, as is
}

// service is the Documents section of the settings, on the module registry;
// then, if set, follows each save once the router is rebuilt (the indexer
// retries the documents it could not index, ADR 0066).
func (analysis *documentAnalysis) service(store wails.SettingsStore, then func(ports.Settings)) *wails.DocumentsService {
	return wails.NewDocumentsService(wails.DocumentsDeps{
		Store:   store,
		Modules: analysis.modulesNow,
		Applied: func(settings ports.Settings) {
			analysis.settingsSaved(settings)
			if then != nil {
				then(settings)
			}
		},
	})
}
