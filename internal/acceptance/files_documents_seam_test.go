package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// E42-46 seam: the only place the steps reach what E42-46 creates — the
// extractor of the files module. Until E42-46 lands, the body marked
// "E42-46:" does nothing, so files.read refuses every document and the
// scenarios of read-documents.feature fail on their assertions; the
// implementation wires it:
//
//	withFilesExtractor: d.Extractor = x (files.Deps.Extractor, the router
//	  cmd/assistant builds over docrouter.FromSettings, the one attachments
//	  use).
//
// Nothing else in the steps names this declaration.

// withFilesExtractor gives the files module the extractor of the documents.
func withFilesExtractor(_ *files.Deps, _ ports.TextExtractor) {
	// E42-46: d.Extractor = x
}
