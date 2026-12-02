package main

import (
	"context"
	"fmt"
	"log"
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

// documentAnalysis is the extractor every reader of documents asks: the
// gate of document analysis over the toolkit's module, the only reader
// (ADR 0086), rebuilt at start and on every change of the settings from
// the user's choice, their consent and the settings' toolkit endpoint.
type documentAnalysis struct {
	// toolkit builds the module "kleia_toolkit" of an endpoint.
	toolkit func(ports.ToolkitSettings) docrouter.Module
	state   atomic.Pointer[documentState]
}

// documentState is the gate of the settings last applied and the module
// it was built over: swapped together, so the address a document is sent
// to is always the one its remote flag and the consent were judged on.
type documentState struct {
	router *docrouter.Router
	module docrouter.Module
}

var _ ports.TextExtractor = (*documentAnalysis)(nil)

// newDocumentAnalysis builds the gate of the settings over the toolkit's
// module. Kleia embeds no reader (E38-18): until the user chooses the
// toolkit to read documents, every type is
// document_analysis.not_configured. The module is remote only off loopback
// and not trusted; remote, the gate runs it only once the user consented
// (docrouter.Module.Remote, ADR 0057).
func newDocumentAnalysis(settings ports.Settings, toolkit func(ports.ToolkitSettings) docrouter.Module) (*documentAnalysis, error) {
	analysis := &documentAnalysis{toolkit: toolkit}
	if err := analysis.apply(settings); err != nil {
		return nil, err
	}
	return analysis, nil
}

// apply rebuilds the gate from the choice and the consent of settings,
// over the toolkit's module of settings.Toolkit (an empty URL is the
// default one).
func (analysis *documentAnalysis) apply(settings ports.Settings) error {
	module := analysis.toolkit(settings.Toolkit)
	router, err := docrouter.FromSettings(settings.Documents, module)
	if err != nil {
		return fmt.Errorf("document analysis: %w", err)
	}
	analysis.state.Store(&documentState{router: router, module: module})
	return nil
}

// types are the document types the toolkit's module reads, in the order
// the settings name them.
func (analysis *documentAnalysis) types() []ports.DocumentType {
	module := analysis.state.Load().module
	var types []ports.DocumentType
	for _, documentType := range ports.DocumentTypes() {
		if module.Supports == nil || module.Supports(documentType) {
			types = append(types, documentType)
		}
	}
	return types
}

// settingsSaved is apply for the services that save the settings.
func (analysis *documentAnalysis) settingsSaved(settings ports.Settings) {
	if err := analysis.apply(settings); err != nil {
		log.Printf("%v", err)
	}
}

// Extract reads the document through the current gate.
func (analysis *documentAnalysis) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	return analysis.state.Load().router.Extract(ctx, data, mediaType) //nolint:wrapcheck // the gate's coded error, as is
}

// service is the Documents section of the settings; then, if set, follows
// each save once the gate is rebuilt (the indexer retries the documents it
// could not index, ADR 0066).
func (analysis *documentAnalysis) service(store wails.SettingsStore, then func(ports.Settings)) *wails.DocumentsService {
	return wails.NewDocumentsService(wails.DocumentsDeps{
		Store: store,
		Types: analysis.types,
		Applied: func(settings ports.Settings) {
			analysis.settingsSaved(settings)
			if then != nil {
				then(settings)
			}
		},
	})
}
