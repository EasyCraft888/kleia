package acceptance_test

import (
	"context"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// E38-4 seam: the only place the steps reach what E38-4 creates — the
// docrouter adapter, ports.DocumentType, the module failures and
// ports.ExtractedText.Module. The declarations and bodies below wire
// them:
//
//	errModuleNotConfigured, errDocumentNoText: ports.ErrModuleNotConfigured
//	  and ports.ErrDocumentNoText, the failures a module reports to have the
//	  next one tried.
//	newDocumentRouter: docrouter.New(the table, keyed by ports.DocumentType,
//	  each sceneModule wrapped in a docrouter.Module whose ID is
//	  m.moduleID(), Supports m.supports(string(t)) and Extract m.extract).
//	defaultDocumentRouter: the router cmd/assistant builds from settings
//	  holding no table — the default one, no module for any type since
//	  E38-18 — over these modules, built by the same exported function
//	  cmd/assistant calls (docrouter.FromSettings), not a copy of it.
//	producedBy: t.Module.
//
// Nothing else in the steps names these packages.

// The failures that make the router try the next module.
var (
	errModuleNotConfigured = ports.ErrModuleNotConfigured
	errDocumentNoText      = ports.ErrDocumentNoText
)

// sceneModule is a module of the scenarios (fakeDocModule), as the seam
// wraps it into a docrouter.Module; a type is "pdf", "image", "office" or
// "other".
type sceneModule interface {
	moduleID() string
	supports(documentType string) bool
	extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)
}

// newDocumentRouter is the router of this table (document type → the ids
// of its modules, in order) over these modules.
func newDocumentRouter(table map[string][]string, modules []sceneModule) (ports.TextExtractor, error) {
	routes := make(docrouter.Table, len(table))
	for t, ids := range table {
		routes[ports.DocumentType(t)] = ids
	}
	return docrouter.New(routes, wrapModules(modules)...)
}

// defaultDocumentRouter is the router Kleia builds at start from settings
// holding no table, over these modules.
func defaultDocumentRouter(modules []sceneModule) (ports.TextExtractor, error) {
	r, _, err := docrouter.FromSettings(ports.DocumentAnalysisSettings{}, wrapModules(modules)...)
	return r, err
}

// wrapModules are the modules of the scenarios as docrouter modules.
func wrapModules(modules []sceneModule) []docrouter.Module {
	wrapped := make([]docrouter.Module, 0, len(modules))
	for _, m := range modules {
		wrapped = append(wrapped, docrouter.Module{
			ID:       m.moduleID(),
			Supports: func(t ports.DocumentType) bool { return m.supports(string(t)) },
			Extract:  m.extract,
		})
	}
	return wrapped
}

// producedBy is the module that produced a text.
func producedBy(t ports.ExtractedText) string {
	return t.Module
}
