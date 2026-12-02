package acceptance_test

import (
	"context"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis seam (E38-4, E47-10): the only place the steps of the
// document analysis reach the docrouter adapter, ports.DocumentType, the
// module failures and ports.ExtractedText.Module.
//
//	errModuleNotConfigured, errDocumentNoText: ports.ErrModuleNotConfigured
//	  and ports.ErrDocumentNoText, the failures of a module the gate reads.
//	documentGate: the gate cmd/assistant builds from the settings over its
//	  one module (docrouter.FromSettings), the sceneModule wrapped in a
//	  docrouter.Module whose ID is module.moduleID(), Supports
//	  module.supports(string(type)) and Extract module.extract.
//	readerSettings: the document analysis settings of a user who chose the
//	  module id to read documents, or not, and consented to it, or not.
//	producedBy: text.Module.
//
// Nothing else in these steps names these packages.

// The failures of a module the gate reads.
var (
	errModuleNotConfigured = ports.ErrModuleNotConfigured
	errDocumentNoText      = ports.ErrDocumentNoText
)

// sceneModule is a module of the scenarios (fakeDocModule), as the seam
// wraps it into a docrouter.Module; a type is "pdf", "image", "office",
// "ebook" or "other".
type sceneModule interface {
	moduleID() string
	// isRemote: the module sends the documents off this computer.
	isRemote() bool
	supports(documentType string) bool
	extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)
}

// documentGate is the gate Kleia builds from the settings over this
// module.
func documentGate(settings ports.DocumentAnalysisSettings, module sceneModule) (ports.TextExtractor, error) {
	return docrouter.FromSettings(settings, docrouter.Module{
		ID:       module.moduleID(),
		Remote:   module.isRemote(),
		Supports: func(documentType ports.DocumentType) bool { return module.supports(string(documentType)) },
		Extract:  module.extract,
	})
}

// readerSettings are the document analysis settings of a user who chose
// the module id to read documents (chosen) and consented to send
// documents to it off this computer (consented).
func readerSettings(id string, chosen, consented bool) ports.DocumentAnalysisSettings {
	var settings ports.DocumentAnalysisSettings
	if chosen {
		settings.Provider = id
	}
	if consented {
		settings.ConsentedAt = map[string]time.Time{id: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)}
	}
	return settings
}

// producedBy is the module that produced a text.
func producedBy(text ports.ExtractedText) string {
	return text.Module
}
