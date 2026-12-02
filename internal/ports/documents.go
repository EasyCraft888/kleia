package ports

import (
	"errors"
	"maps"
	"time"
)

// DocumentType is the type of a document as document analysis
// (CapabilityDocumentAnalysis) sees it, found from its media type.
type DocumentType string

// The document types.
const (
	DocumentPDF   DocumentType = "pdf"
	DocumentImage DocumentType = "image"
	// DocumentOffice is a Word, Excel or PowerPoint document.
	DocumentOffice DocumentType = "office"
	// DocumentEbook is an EPUB book (ADR 0067).
	DocumentEbook DocumentType = "ebook"
	DocumentOther DocumentType = "other"
)

// The failures of the module of document analysis the gate reads: the
// module is not configured (its address missing), or it found no text in
// the document (a scanned PDF for a text reader). Any other failure is the
// gate's answer.
var (
	ErrModuleNotConfigured = errors.New("document analysis module not configured")
	ErrDocumentNoText      = errors.New("document holds no text")
)

// DocumentTypes are the document types, in the order the settings name
// them.
func DocumentTypes() []DocumentType {
	return []DocumentType{DocumentPDF, DocumentImage, DocumentOffice, DocumentEbook, DocumentOther}
}

// DocumentAnalysisSettings are the user's settings of document analysis
// (ADR 0057, 0086): who reads documents, and the dated consents to send
// them off this computer.
type DocumentAnalysisSettings struct {
	// Provider is who reads documents: KleiaToolkit, the only reader, or
	// "" for no one, the default: Kleia then reads no document.
	Provider string
	// ConsentedAt is when the user consented to send documents to a
	// module off this computer, by module id (KleiaToolkit).
	ConsentedAt map[string]time.Time
}

// Chosen tells whether the user chose who reads documents.
func (settings DocumentAnalysisSettings) Chosen() bool { return settings.Provider != "" }

// Clone returns a deep copy; a nil map stays nil.
func (settings DocumentAnalysisSettings) Clone() DocumentAnalysisSettings {
	return DocumentAnalysisSettings{Provider: settings.Provider, ConsentedAt: maps.Clone(settings.ConsentedAt)}
}
