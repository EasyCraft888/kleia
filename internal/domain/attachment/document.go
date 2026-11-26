package attachment

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultMaxPDFPages is the default page limit of a PDF (E17-10).
const DefaultMaxPDFPages = 500

// IsDocument tells the kinds a model reads as text when it does not read
// them natively: through the text pipeline of E17-9 (budget, the user's
// choice over it, <file> delimiters). An Office document is always read as
// text: no model reads one natively (E17-11); an audio or a video is always
// read as its transcript (E17-13, ReadPart).
func IsDocument(kind ports.AttachmentKind) bool {
	return kind == ports.AttachmentText || kind == ports.AttachmentPDF || kind == ports.AttachmentOffice || IsTranscribed(kind)
}

// Document is the text a model reads of a document attachment, and the
// sheets of a spreadsheet cut to the row limit (CapSheets).
type Document struct {
	Text   string
	Sheets []ports.SheetCut
}

// ReadDocument is the text a model reads of a document attachment: a text
// file decoded (attachment.binary when it does not decode); a PDF extracted
// by x, page by page, each page after its marker (PagedText); an Office
// document extracted by x as Markdown, each sheet of a spreadsheet cut to
// limits.MaxSheetRows rows (CapSheets); an image read by x like a PDF (its
// text recognised, none attachment.no_text_layer) — files.read reads image
// files so (E42-46), attachments never do (IsDocument). No extractor is
// attachment.kind_not_supported, a password attachment.encrypted, a PDF
// with no page of text attachment.no_text_layer, and a failure of the
// extractor attachment.document_unreadable (attachment.office_unreadable
// for an Office document), a type no module of document analysis reads
// document_analysis.not_configured; a cancellation is returned as is.
func ReadDocument(ctx context.Context, x ports.TextExtractor, limits ports.AttachmentLimits, p ports.AttachmentPart, data []byte) (Document, error) {
	switch p.Kind {
	case ports.AttachmentText:
		text, ok := DecodeText(data, p.MediaType)
		if !ok {
			return Document{}, refuse(errcode.AttachmentBinary, "name", p.Name)
		}
		return Document{Text: text}, nil
	case ports.AttachmentPDF, ports.AttachmentOffice, ports.AttachmentImage:
	default:
		return Document{}, refuse(errcode.AttachmentKindNotSupported, "kind", string(p.Kind), "name", p.Name)
	}
	if x == nil {
		return Document{}, refuse(errcode.AttachmentKindNotSupported, "kind", string(p.Kind), "name", p.Name)
	}
	extracted, err := x.Extract(ctx, data, p.MediaType)
	if err != nil {
		return Document{}, extractionFailure(ctx, p.Kind, p.Name, err)
	}
	return fromExtracted(limits, p, extracted)
}

// fromExtracted is the document a model reads of the extracted text of a
// PDF or an Office file p: the Markdown of an Office file, its sheets cut
// for a spreadsheet; the pages of a PDF after their markers, none with text
// attachment.no_text_layer.
func fromExtracted(limits ports.AttachmentLimits, p ports.AttachmentPart, extracted ports.ExtractedText) (Document, error) {
	if p.Kind == ports.AttachmentOffice {
		if !IsSpreadsheet(p.MediaType) {
			return Document{Text: extracted.Text}, nil
		}
		text, cuts := CapSheets(extracted.Text, withDefaults(limits).MaxSheetRows)
		return Document{Text: text, Sheets: cuts}, nil
	}
	if !hasText(extracted) {
		return Document{}, refuse(errcode.AttachmentNoTextLayer, "name", p.Name)
	}
	if extracted.Pages == nil {
		return Document{Text: extracted.Text}, nil
	}
	return Document{Text: PagedText(extracted.Pages)}, nil
}

// extractionFailure is the code of a failed extraction of a document of
// this kind; a type no module of document analysis reads stays
// document_analysis.not_configured {type} (E38-4).
func extractionFailure(ctx context.Context, kind ports.AttachmentKind, name string, err error) error {
	coded, isCoded := errcode.As(err)
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("attachment: %w", ctx.Err())
	case isCoded && coded.Code == errcode.DocumentAnalysisNotConfigured:
		return fmt.Errorf("attachment: %w", err)
	case errors.Is(err, ports.ErrDocumentEncrypted):
		return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentEncrypted, err, "name", name))
	case kind == ports.AttachmentOffice:
		return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentOfficeUnreadable, err, "name", name))
	}
	return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentDocumentUnreadable, err, "name", name))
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

// PagedText joins the text of the pages of a document, each after the
// marker of its page, "[page 2 of 12]"; a page without a text layer is its
// marker only, saying so: the model knows what it does not see.
func PagedText(pages []string) string {
	var b strings.Builder
	total := strconv.Itoa(len(pages))
	for i, page := range pages {
		if i > 0 {
			b.WriteString("\n")
		}
		marker := "[page " + strconv.Itoa(i+1) + " of " + total
		page = strings.TrimSpace(page)
		if page == "" {
			b.WriteString(marker + " — no selectable text]\n")
			continue
		}
		b.WriteString(marker + "]\n" + page + "\n")
	}
	return b.String()
}

// WithTextExtractor gives the Keeper the extractor of the text of
// documents: a PDF the user attaches is opened at once, for its page count
// and to refuse one protected by a password or over the page limit.
func WithTextExtractor(x ports.TextExtractor) KeeperOption {
	return func(k *Keeper) { k.extractor = x }
}

// inspected is what inspect reads of a document: its page count, and the
// length of the text a model reads of it (page markers included for a PDF,
// sheets cut for a spreadsheet); zero: not a document, or unknown.
type inspected struct {
	pages     int
	textBytes int64
}

// keptUnread tells a PDF kept although its text could not be read: a
// model that reads PDFs natively may still read it — one the extractor
// cannot read, or one no module of document analysis reads (E38-4).
func keptUnread(kind ports.AttachmentKind, failure error) bool {
	coded, ok := errcode.As(failure)
	if !ok {
		return false
	}
	return coded.Code == errcode.AttachmentDocumentUnreadable ||
		(kind == ports.AttachmentPDF && coded.Code == errcode.DocumentAnalysisNotConfigured)
}

// inspect opens the documents among files, before anything is stored, and
// returns the page count and the text length of each file. A document
// protected by a password is attachment.encrypted, a PDF over the page
// limit attachment.too_many_pages. A PDF the extractor cannot read is kept,
// its page count unknown: a model that reads PDFs natively may still read
// it; for one that does not, sending it fails with
// attachment.document_unreadable (document_analysis.not_configured when no
// module reads PDFs). An Office document the extractor cannot
// read is refused at once, attachment.office_unreadable: no model reads one
// natively (E17-11).
func (k *Keeper) inspect(ctx context.Context, limits ports.AttachmentLimits, files []File) ([]inspected, error) {
	out := make([]inspected, len(files))
	if k.extractor == nil {
		return out, nil
	}
	limits = withDefaults(limits)
	for i, f := range files {
		mediaType, kind, ok := Detect(f.Data)
		if !ok || (kind != ports.AttachmentPDF && kind != ports.AttachmentOffice) {
			continue
		}
		extracted, err := k.extractor.Extract(ctx, f.Data, mediaType)
		if err != nil {
			failure := extractionFailure(ctx, kind, f.Name, err)
			if keptUnread(kind, failure) {
				continue
			}
			return nil, failure
		}
		pages := len(extracted.Pages)
		if pages > limits.MaxPDFPages {
			return nil, refuse(errcode.AttachmentTooManyPages, "name", f.Name,
				"pages", strconv.Itoa(pages), "limit", strconv.Itoa(limits.MaxPDFPages))
		}
		out[i] = inspected{pages: pages}
		// The text a model reads, as ReadDocument gives it: it estimates the
		// tokens of the file (E17-15).
		if doc, err := fromExtracted(limits, ports.AttachmentPart{Name: f.Name, MediaType: mediaType, Kind: kind}, extracted); err == nil {
			out[i].textBytes = int64(len(doc.Text))
		}
	}
	return out, nil
}
