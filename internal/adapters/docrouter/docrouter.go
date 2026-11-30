// Package docrouter is the router of document analysis
// (ports.CapabilityDocumentAnalysis, E38-4): the one ports.TextExtractor
// every reader of documents asks for their text. It finds the document's
// type from its media type, walks the ordered modules the routing table
// lists for that type and returns the first text produced, naming the
// module that produced it.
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

// Module is a module of document analysis: an id the routing table names
// it by, the types it reads, and its extraction. Extract reports
// ports.ErrModuleNotConfigured or ports.ErrDocumentNoText to have the
// router try the next module; any other failure is the router's answer. A
// module answering ErrDocumentNoText returns the page count of the
// document when it knows it (its empty pages): the attachments check it
// against the page limit.
type Module struct {
	ID       string
	Supports func(ports.DocumentType) bool
	Extract  func(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error)
	// Remote: the module sends the document off this computer (an address
	// ports.LeavesMachine says leaves it, or a model provider not trusted).
	// FromSettings runs it only once the user consented to it (ADR 0057).
	Remote bool
}

// Table is the routing table: the ids of the modules of each document
// type, in the order they are tried. A type absent, or with no module, is
// not configured.
type Table map[ports.DocumentType][]string

// Router is a ports.TextExtractor over the modules of a routing table.
type Router struct {
	routes map[ports.DocumentType][]Module
}

var _ ports.TextExtractor = (*Router)(nil)

// New is the router of this table over these modules. A module without an
// id or an extraction, two modules of the same id, or a table naming a
// module not given is a failure.
func New(table Table, modules ...Module) (*Router, error) {
	byID := make(map[string]Module, len(modules))
	for _, module := range modules {
		if module.ID == "" || module.Extract == nil {
			return nil, fmt.Errorf("docrouter: module %q has no id or no extraction", module.ID)
		}
		if _, duplicate := byID[module.ID]; duplicate {
			return nil, fmt.Errorf("docrouter: two modules have the id %q", module.ID)
		}
		byID[module.ID] = module
	}
	routes := make(map[ports.DocumentType][]Module, len(table))
	for documentType, ids := range table {
		for _, id := range ids {
			module, ok := byID[id]
			if !ok {
				return nil, fmt.Errorf("docrouter: the table sends %s documents to %q, an unknown module", documentType, id)
			}
			routes[documentType] = append(routes[documentType], module)
		}
	}
	return &Router{routes: routes}, nil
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

// Extract walks the modules of the document's type, in order. The next
// module is tried only when one does not support the type, is not
// configured, or finds no text; the first text produced is returned with
// the module's id. When every module that ran found no text, the textless
// result with the most pages is returned (the last of them on a tie): a
// scanned PDF keeps its page count; when none ran, the type is document_analysis.not_configured
// {type}. A cancellation stops the walk.
func (router *Router) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	documentType := TypeOf(mediaType)
	var (
		textless *ports.ExtractedText
		skipped  []error
	)
	for _, module := range router.routes[documentType] {
		if err := ctx.Err(); err != nil {
			return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", err)
		}
		if module.Supports != nil && !module.Supports(documentType) {
			continue
		}
		text, err := module.Extract(ctx, data, mediaType)
		text.Module = module.ID
		switch {
		case errors.Is(err, ports.ErrModuleNotConfigured):
			skipped = append(skipped, fmt.Errorf("module %s: %w", module.ID, err))
		case errors.Is(err, ports.ErrDocumentNoText), err == nil && !hasText(text):
			if textless == nil || len(text.Pages) >= len(textless.Pages) {
				textless = &text
			}
		case err != nil:
			return ports.ExtractedText{}, fmt.Errorf("docrouter: module %s: %w", module.ID, err)
		default:
			return text, nil
		}
	}
	if textless != nil {
		return *textless, nil
	}
	return ports.ExtractedText{}, errcode.Wrap(errcode.DocumentAnalysisNotConfigured, errors.Join(skipped...), "type", string(documentType))
}

func hasText(text ports.ExtractedText) bool {
	if strings.TrimSpace(text.Text) != "" {
		return true
	}
	for _, page := range text.Pages {
		if strings.TrimSpace(page) != "" {
			return true
		}
	}
	for _, chapter := range text.Chapters {
		if strings.TrimSpace(chapter.Text) != "" {
			return true
		}
	}
	return false
}

// FromSettings is the router of the user's routing table (E38-9): the
// effective table of the settings, the default one when they hold none,
// over these modules. cmd/assistant builds it at start and on every change
// of the settings.
//
// An id the table names that is not among the modules (a module this build
// lacks, a typo in the file) is dropped from its type, which then follows
// the usual rule: its next module, or document_analysis.not_configured.
// The dropped ids are returned, as "type/id", for the caller to log.
//
// A remote module the user never consented to (no date for its id in
// settings.ConsentedAt) is kept in its routes but reads nothing: it answers
// ports.ErrModuleNotConfigured, so the next module is tried and nothing
// leaves the computer. The remote modules do not check the consent
// themselves: this is the gate.
func FromSettings(settings ports.DocumentAnalysisSettings, modules ...Module) (*Router, []string, error) {
	known := make(map[string]bool, len(modules))
	gated := make([]Module, 0, len(modules))
	for _, module := range modules {
		if _, consented := settings.ConsentedAt[module.ID]; module.Remote && !consented {
			module.Extract = withoutConsent
		}
		known[module.ID] = true
		gated = append(gated, module)
	}
	table := Table(settings.Table())
	var dropped []string
	for _, documentType := range ports.DocumentTypes() {
		ids, ok := table[documentType]
		if !ok {
			continue
		}
		kept := make([]string, 0, len(ids))
		for _, id := range ids {
			if known[id] {
				kept = append(kept, id)
			} else {
				dropped = append(dropped, string(documentType)+"/"+id)
			}
		}
		table[documentType] = kept
	}
	router, err := New(table, gated...)
	return router, dropped, err
}

// withoutConsent is the extraction of a remote module the user never
// consented to.
func withoutConsent(context.Context, []byte, string) (ports.ExtractedText, error) {
	return ports.ExtractedText{}, fmt.Errorf("docrouter: no consent to this remote module: %w", ports.ErrModuleNotConfigured)
}
