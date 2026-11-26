package ports

import "errors"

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
