package ports

import (
	"errors"
	"maps"
	"slices"
	"time"
)

// DocumentType is the type of a document as the router of document
// analysis (CapabilityDocumentAnalysis) routes it, found from its media
// type: each type has its ordered modules in the routing table.
type DocumentType string

// The document types.
const (
	DocumentPDF   DocumentType = "pdf"
	DocumentImage DocumentType = "image"
	// DocumentOffice is a Word, Excel or PowerPoint document.
	DocumentOffice DocumentType = "office"
	DocumentOther  DocumentType = "other"
)

// The failures of a module of document analysis that make the router try
// the next module of the type: the module is not configured (its program,
// key or address missing), or it found no text in the document (a scanned
// PDF for a text reader). Any other failure is the router's answer.
var (
	ErrModuleNotConfigured = errors.New("document analysis module not configured")
	ErrDocumentNoText      = errors.New("document holds no text")
)

// EmbeddedDocumentModule is the id of the embedded reader of documents in
// the routing table, until E38-18 removes it.
const EmbeddedDocumentModule = "embedded"

// DocumentTypes are the document types, in the order the settings list
// them.
func DocumentTypes() []DocumentType {
	return []DocumentType{DocumentPDF, DocumentImage, DocumentOffice, DocumentOther}
}

// DefaultDocumentRoutes is the routing table Kleia starts with: PDF and
// Office documents to the embedded reader, so attachments read as they did
// before the router; E38-18 empties it when the reader goes.
func DefaultDocumentRoutes() map[DocumentType][]string {
	return map[DocumentType][]string{
		DocumentPDF:    {EmbeddedDocumentModule},
		DocumentOffice: {EmbeddedDocumentModule},
	}
}

// DocumentAnalysisSettings are the user's routing of document analysis
// (E38-9, ADR 0057): the ordered ids of the modules of each document type,
// and the dated consents to the remote modules.
type DocumentAnalysisSettings struct {
	// Routes are the module ids of each type, in the order they are tried;
	// nil is the default table (DefaultDocumentRoutes), a type absent or
	// empty has no module.
	Routes map[DocumentType][]string
	// ConsentedAt is when the user consented to send documents to each
	// remote module, by module id: asked once per module, whatever the
	// type, and kept by a reset of the table.
	ConsentedAt map[string]time.Time
}

// Table is the effective routing table: Routes, or the default table when
// the user wrote none. The result is a copy.
func (d DocumentAnalysisSettings) Table() map[DocumentType][]string {
	if d.Routes == nil {
		return DefaultDocumentRoutes()
	}
	return d.Clone().Routes
}

// Clone returns a deep copy; nil maps stay nil (nil Routes is the default
// table).
func (d DocumentAnalysisSettings) Clone() DocumentAnalysisSettings {
	var out DocumentAnalysisSettings
	if d.Routes != nil {
		out.Routes = make(map[DocumentType][]string, len(d.Routes))
		for t, ids := range d.Routes {
			out.Routes[t] = slices.Clone(ids)
		}
	}
	if d.ConsentedAt != nil {
		out.ConsentedAt = maps.Clone(d.ConsentedAt)
	}
	return out
}
