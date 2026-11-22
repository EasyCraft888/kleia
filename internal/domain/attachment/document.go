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
// choice over it, <file> delimiters).
func IsDocument(kind ports.AttachmentKind) bool {
	return kind == ports.AttachmentText || kind == ports.AttachmentPDF
}

// DocumentText is the text a model reads of a document attachment: a text
// file decoded (attachment.binary when it does not decode), a PDF extracted
// by x, page by page, each page after its marker (PagedText). For a PDF, no
// extractor is attachment.kind_not_supported, a password
// attachment.encrypted, no page with text attachment.no_text_layer, and a
// failure of the extractor attachment.document_unreadable; a cancellation
// is returned as is.
func DocumentText(ctx context.Context, x ports.TextExtractor, p ports.AttachmentPart, data []byte) (string, error) {
	switch p.Kind {
	case ports.AttachmentText:
		text, ok := DecodeText(data, p.MediaType)
		if !ok {
			return "", refuse(errcode.AttachmentBinary, "name", p.Name)
		}
		return text, nil
	case ports.AttachmentPDF:
	default:
		return "", refuse(errcode.AttachmentKindNotSupported, "kind", string(p.Kind), "name", p.Name)
	}
	if x == nil {
		return "", refuse(errcode.AttachmentKindNotSupported, "kind", string(p.Kind), "name", p.Name)
	}
	extracted, err := x.Extract(ctx, data, p.MediaType)
	if err != nil {
		return "", extractionFailure(ctx, p.Name, err)
	}
	if !hasText(extracted) {
		return "", refuse(errcode.AttachmentNoTextLayer, "name", p.Name)
	}
	if extracted.Pages == nil {
		return extracted.Text, nil
	}
	return PagedText(extracted.Pages), nil
}

// extractionFailure is the code of a failed extraction.
func extractionFailure(ctx context.Context, name string, err error) error {
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("attachment: %w", ctx.Err())
	case errors.Is(err, ports.ErrDocumentEncrypted):
		return fmt.Errorf("attachment: %w", errcode.Wrap(errcode.AttachmentEncrypted, err, "name", name))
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

// inspect reads the PDFs among files, before anything is stored, and
// returns the page count of each file (zero: not a PDF, or unknown). A PDF
// protected by a password is attachment.encrypted, one over the page limit
// attachment.too_many_pages. A PDF the extractor cannot read is kept, its
// page count unknown: a model that reads PDFs natively may still read it;
// for one that does not, sending it fails with
// attachment.document_unreadable.
func (k *Keeper) inspect(ctx context.Context, limits ports.AttachmentLimits, files []File) ([]int, error) {
	pages := make([]int, len(files))
	if k.extractor == nil {
		return pages, nil
	}
	limits = withDefaults(limits)
	for i, f := range files {
		if _, kind, ok := Detect(f.Data); !ok || kind != ports.AttachmentPDF {
			continue
		}
		extracted, err := k.extractor.Extract(ctx, f.Data, mediaPDF)
		if err != nil {
			failure := extractionFailure(ctx, f.Name, err)
			if coded, ok := errcode.As(failure); ok && coded.Code == errcode.AttachmentDocumentUnreadable {
				continue
			}
			return nil, failure
		}
		pages[i] = len(extracted.Pages)
		if pages[i] > limits.MaxPDFPages {
			return nil, refuse(errcode.AttachmentTooManyPages, "name", f.Name,
				"pages", strconv.Itoa(pages[i]), "limit", strconv.Itoa(limits.MaxPDFPages))
		}
	}
	return pages, nil
}

// mediaPDF is the media type of a PDF.
const mediaPDF = "application/pdf"
