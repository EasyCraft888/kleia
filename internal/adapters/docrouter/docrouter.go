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
	for _, m := range modules {
		if m.ID == "" || m.Extract == nil {
			return nil, fmt.Errorf("docrouter: module %q has no id or no extraction", m.ID)
		}
		if _, dup := byID[m.ID]; dup {
			return nil, fmt.Errorf("docrouter: two modules have the id %q", m.ID)
		}
		byID[m.ID] = m
	}
	routes := make(map[ports.DocumentType][]Module, len(table))
	for t, ids := range table {
		for _, id := range ids {
			m, ok := byID[id]
			if !ok {
				return nil, fmt.Errorf("docrouter: the table sends %s documents to %q, an unknown module", t, id)
			}
			routes[t] = append(routes[t], m)
		}
	}
	return &Router{routes: routes}, nil
}

// TypeOf is the document type of a media type: any image is an image; a
// PDF, an Office document (Word, Excel, PowerPoint, their OpenDocument
// counterparts) as the attachments take them; anything else other.
func TypeOf(mediaType string) ports.DocumentType {
	base, _, _ := strings.Cut(mediaType, ";")
	base = strings.ToLower(strings.TrimSpace(base))
	if strings.HasPrefix(base, "image/") {
		return ports.DocumentImage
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
func (r *Router) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	t := TypeOf(mediaType)
	var (
		textless *ports.ExtractedText
		skipped  []error
	)
	for _, m := range r.routes[t] {
		if err := ctx.Err(); err != nil {
			return ports.ExtractedText{}, fmt.Errorf("docrouter: %w", err)
		}
		if m.Supports != nil && !m.Supports(t) {
			continue
		}
		text, err := m.Extract(ctx, data, mediaType)
		text.Module = m.ID
		switch {
		case errors.Is(err, ports.ErrModuleNotConfigured):
			skipped = append(skipped, fmt.Errorf("module %s: %w", m.ID, err))
		case errors.Is(err, ports.ErrDocumentNoText), err == nil && !hasText(text):
			if textless == nil || len(text.Pages) >= len(textless.Pages) {
				textless = &text
			}
		case err != nil:
			return ports.ExtractedText{}, fmt.Errorf("docrouter: module %s: %w", m.ID, err)
		default:
			return text, nil
		}
	}
	if textless != nil {
		return *textless, nil
	}
	return ports.ExtractedText{}, errcode.Wrap(errcode.DocumentAnalysisNotConfigured, errors.Join(skipped...), "type", string(t))
}

func hasText(t ports.ExtractedText) bool {
	if strings.TrimSpace(t.Text) != "" {
		return true
	}
	for _, page := range t.Pages {
		if strings.TrimSpace(page) != "" {
			return true
		}
	}
	return false
}

// EmbeddedModule is the id of the embedded reader (docextract) in the
// routing table, until E38-18 removes it.
const EmbeddedModule = "embedded"

// DefaultTable is the routing table Kleia starts with: PDF and Office
// documents to the embedded reader, so attachments read as they did before
// the router; E38-18 empties it when the reader goes.
func DefaultTable() Table {
	return Table{
		ports.DocumentPDF:    {EmbeddedModule},
		ports.DocumentOffice: {EmbeddedModule},
	}
}

// Default is the router Kleia builds at start: the default table over the
// embedded reader x, registered as the module "embedded" for PDF and
// Office documents, and the extra modules, registered with no route.
func Default(x ports.TextExtractor, extra ...Module) (*Router, error) {
	return New(DefaultTable(), append([]Module{{
		ID: EmbeddedModule,
		Supports: func(t ports.DocumentType) bool {
			return t == ports.DocumentPDF || t == ports.DocumentOffice
		},
		Extract: x.Extract,
	}}, extra...)...)
}
