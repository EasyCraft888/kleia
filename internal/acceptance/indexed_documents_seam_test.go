package acceptance_test

import (
	"context"
	"errors"

	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// E25-2 seam: the only place the steps reach what E25-2 creates — the
// extractor of the indexer, its limits on documents and the files it could
// not index. Until E25-2 lands, the bodies marked "E25-2:" do nothing or
// report nothing, so the scenarios of documents.feature fail on their
// assertions; the implementation wires them:
//
//	withDocumentExtractor: d.Extractor = the gate (knowledge.Deps.Extractor,
//	  the one cmd/assistant builds over docrouter.FromSettings).
//	withDocumentLimits: the indexer's own limits on a document, in bytes
//	  (knowledge.max_document_mib, stat-checked before any read or upload)
//	  and on its extracted text (knowledge.max_extracted_text_mib).
//	notIndexed: p.Failed, each {Ref, Code, Params} converted field for field.
//	notIndexedCount: p.FailedCount.
//
// indexRouter is already wired: the gate Kleia builds from the document
// analysis settings, by the same exported function cmd/assistant calls,
// over the module of the scenario the settings name as the reader of
// documents.
//
// Nothing else in the steps names these declarations.

// indexReaderModule is a module of document analysis of the scenarios, as
// the seam wraps it into a docrouter.Module.
type indexReaderModule interface {
	moduleID() string
	remote() bool
	// readsType tells whether the module reads the document type.
	readsType(documentType ports.DocumentType) bool
	extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)
}

// indexRouter is the gate of these document analysis settings over the
// module they name as the reader of documents: a remote module the user
// did not consent to reads nothing. When the settings name none of the
// modules, the gate is over the first one, which then reads nothing.
func indexRouter(s ports.DocumentAnalysisSettings, modules []indexReaderModule) (ports.TextExtractor, error) {
	if len(modules) == 0 {
		return nil, errors.New("no module of document analysis in the scenario")
	}
	reader := modules[0]
	for _, module := range modules {
		if module.moduleID() == s.Provider {
			reader = module
		}
	}
	r, err := docrouter.FromSettings(s, docrouter.Module{
		ID: reader.moduleID(), Remote: reader.remote(), Supports: reader.readsType, Extract: reader.extract,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the gate's own failure, reported by the step
	}
	return r, nil
}

// withDocumentExtractor gives the indexer the extractor of the documents.
func withDocumentExtractor(d *knowledge.Deps, x ports.TextExtractor) {
	d.Extractor = x
}

// withDocumentLimits gives the indexer its limits on documents, in bytes.
func withDocumentLimits(d *knowledge.Deps, document, text int64) {
	d.DocumentLimits = func() knowledge.DocumentLimits {
		return knowledge.DocumentLimits{MaxBytes: document, MaxText: text}
	}
}

// notIndexedFile is a file the indexer could not index, as the progress
// reports it.
type notIndexedFile struct {
	Ref    string
	Code   string
	Params map[string]string
}

// notIndexed are the files the last pass could not index.
func notIndexed(p knowledge.Progress) []notIndexedFile {
	out := make([]notIndexedFile, 0, len(p.Failed))
	for _, f := range p.Failed {
		out = append(out, notIndexedFile{Ref: f.Ref, Code: string(f.Code), Params: f.Params})
	}
	return out
}

// notIndexedCount is how many files the last pass could not index.
func notIndexedCount(p knowledge.Progress) int {
	return p.FailedCount
}
