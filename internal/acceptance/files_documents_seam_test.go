package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// E42-46 seam: the only place the steps reach what E42-46 creates — the
// extractor of the files module (files.Deps.Extractor, the router
// cmd/assistant builds over docrouter.FromSettings, the one attachments
// use).
//
// Nothing else in the steps names this declaration.

// withFilesExtractor gives the files module the extractor of the documents.
func withFilesExtractor(d *files.Deps, x ports.TextExtractor) {
	d.Extractor = x
}
