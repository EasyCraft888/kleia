// Package docrouter is the gate of document analysis
// (ports.CapabilityDocumentAnalysis): the one ports.TextExtractor every
// reader of documents asks for their text. Document analysis has a single
// module on the desktop, the Kleia toolkit (ADR 0086): the gate finds the
// document's type from its media type and hands the document to that
// module when the user chose it and it reads the type.
package docrouter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Module is the module of document analysis: its id, the types it reads,
// and its extraction. Extract reports ports.ErrModuleNotConfigured when it
// cannot run, and ports.ErrDocumentNoText, with the page count of the
// document when it knows it (its empty pages), when the document holds no
// text: the attachments check the pages against the page limit.
type Module struct {
	ID       string
	Supports func(ports.DocumentType) bool
	Extract  func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)
	// Remote: the module sends the document off this computer (an address
	// ports.LeavesMachine says leaves it). FromSettings runs it only once
	// the user consented to it (ADR 0057).
	Remote bool
}

// Router is a ports.TextExtractor over the module of document analysis.
type Router struct {
	module Module
	// reads: the user chose the module, and consented to it if it is
	// remote.
	reads bool
}

var _ ports.TextExtractor = (*Router)(nil)

// FromSettings is the gate of the user's settings over module:
// cmd/assistant builds it at start and on every change of the settings. A
// module without an id or an extraction is a failure.
//
// The module reads a document only when the settings name it as the
// reader of documents (settings.Provider). A remote module the user never
// consented to (no date for its id in settings.ConsentedAt) reads nothing
// either. In both cases the module is never called, so nothing leaves the
// computer, and every type is document_analysis.not_configured. The module
// does not check the choice nor the consent itself: this is the gate.
func FromSettings(settings ports.DocumentAnalysisSettings, module Module) (*Router, error) {
	if module.ID == "" || module.Extract == nil {
		return nil, fmt.Errorf("docrouter: module %q has no id or no extraction", module.ID)
	}
	_, consented := settings.ConsentedAt[module.ID]
	return &Router{module: module, reads: settings.Provider == module.ID && (consented || !module.Remote)}, nil
}

// TypeOf is the document type of a media type: any image is an image; an
// EPUB a book (ADR 0067); a PDF, an Office document (Word, Excel,
// PowerPoint, their OpenDocument counterparts) as the attachments take
// them; anything else other.
func TypeOf(mediaType string) ports.DocumentType {
	base, _, _ := strings.Cut(mediaType, ";")
	base = strings.ToLower(strings.TrimSpace(base))
	if strings.HasPrefix(base, "image/") {
		return ports.DocumentImage
	}
	if base == ports.EPUBMediaType {
		return ports.DocumentEbook
	}
	switch kind, _ := attachment.KindOf(base); kind {
	case ports.AttachmentPDF:
		return ports.DocumentPDF
	case ports.AttachmentOffice:
		return ports.DocumentOffice
	default:
		return ports.DocumentOther
	}
}

// Extract hands the document to the module and returns its text, with the
// module's id. When the user did not choose the module, or did not consent
// to it while it is remote, for a type the module does not read, or when
// the module is not configured, the answer is
// document_analysis.not_configured {type}. A document the module finds no
// text in comes back textless, with the pages it counted: a scanned PDF
// keeps its page count. Any other failure is returned as is.
func (router *Router) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	documentType := TypeOf(mediaType)
	module := router.module
	if !router.reads || (module.Supports != nil && !module.Supports(documentType)) {
		return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", errcode.New(errcode.DocumentAnalysisNotConfigured, "type", string(documentType)))
	}
	if err := ctx.Err(); err != nil {
		return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", err)
	}
	text, err := module.Extract(ctx, data, mediaType)
	text.Module = module.ID
	switch {
	case errors.Is(err, ports.ErrModuleNotConfigured):
		return ports.ExtractedText{}, errcode.Wrap(errcode.DocumentAnalysisNotConfigured, err, "type", string(documentType))
	case errors.Is(err, ports.ErrDocumentNoText):
		return text, nil
	case err != nil:
		return ports.ExtractedText{}, fmt.Errorf("docrouter: module %s: %w", module.ID, err)
	}
	return text, nil
}
