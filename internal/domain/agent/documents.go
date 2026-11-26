package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// WithTextExtractor gives the agent the extractor of the text of documents:
// a PDF reaches a model that does not read PDFs natively as its extracted
// text (E17-10). Without it, such a PDF is attachment.kind_not_supported.
func WithTextExtractor(x ports.TextExtractor) Option {
	return func(a *Agent) { a.extractor = x }
}

// DocumentLabel is the text the model reads before a PDF it reads
// natively: the file name, for it to refer to the document.
func DocumentLabel(name string) string { return "[pdf: " + name + "]" }

// Unextracted is the text the model reads in place of an earlier PDF it
// does not read natively and whose text Kleia could not extract (a scan, a
// damaged or protected file).
func Unextracted(name string) string {
	return fmt.Sprintf("[pdf: %s — not shown, no text could be extracted and the current model can't read PDFs]", name)
}

// UnextractedOffice is the text the model reads in place of an earlier
// Office document whose text Kleia can no longer extract (the extractor
// changed, or is missing): it was read when the message was sent.
func UnextractedOffice(name string) string {
	return fmt.Sprintf("[office: %s — not shown, no text could be extracted]", name)
}

// document resolves a PDF the model reads natively: its label, then its
// bytes as they are.
func (r *resolver) document(ctx context.Context, att ports.AttachmentPart) ([]ports.Part, error) {
	data, err := r.bytes(ctx, att.ID)
	if err != nil {
		return nil, err
	}
	return []ports.Part{
		ports.TextPart{Text: DocumentLabel(att.Name)},
		ports.DocumentPart{Name: att.Name, MediaType: "application/pdf", Data: data},
	}, nil
}

// unextracted tells whether err is the failure to extract the text of an
// earlier PDF or Office document, and returns its placeholder (Unextracted,
// UnextractedOffice): the history never refuses a request, the new message
// was refused instead.
func (r *resolver) unextracted(p ports.Part, err error) (string, bool) {
	att, ok := p.(ports.AttachmentPart)
	if !ok || (att.Kind != ports.AttachmentPDF && att.Kind != ports.AttachmentOffice) {
		return "", false
	}
	coded, ok := errcode.As(err)
	if !ok {
		return "", false
	}
	switch coded.Code {
	case errcode.AttachmentNoTextLayer, errcode.AttachmentDocumentUnreadable, errcode.AttachmentEncrypted,
		errcode.AttachmentKindNotSupported, errcode.AttachmentOfficeUnreadable, errcode.DocumentAnalysisNotConfigured:
	default:
		return "", false
	}
	if att.Kind == ports.AttachmentOffice {
		if !slices.Contains(r.offices, att.Name) {
			r.offices = append(r.offices, att.Name)
		}
		return UnextractedOffice(att.Name), true
	}
	r.pdfs.omit(att.Name)
	return Unextracted(att.Name), true
}

// pdfPlan decides how the model reads the PDFs of a request: natively when
// it can, from the newest, while they fit together in its PDF limits
// (pages, size); as extracted text otherwise. It keeps, for the notices of
// the Send, the PDFs read as text over the limits and the earlier ones the
// model gets no text of.
type pdfPlan struct {
	asText map[string]bool
	over   []string
	// overTold, omittedTold: the user was told, once per Send.
	overTold    bool
	omitted     []string
	omittedTold bool
	reads       bool
}

func newPDFPlan() pdfPlan { return pdfPlan{asText: map[string]bool{}} }

// plan walks the parts of the request, from the newest, and marks the PDFs
// over the model's limits as read as text. A PDF of unknown page count
// counts for its size only.
func (p *pdfPlan) plan(caps ports.Capabilities, msgs [][]ports.Part) {
	p.reads = caps.PDF
	p.asText = map[string]bool{}
	if !caps.PDF {
		return
	}
	pages, size := 0, int64(0)
	full := false
	for i := len(msgs) - 1; i >= 0; i-- {
		for j := len(msgs[i]) - 1; j >= 0; j-- {
			att, ok := msgs[i][j].(ports.AttachmentPart)
			if !ok || att.Kind != ports.AttachmentPDF {
				continue
			}
			full = full || (caps.MaxPDFPages > 0 && pages+att.Pages > caps.MaxPDFPages) ||
				(caps.MaxPDFBytes > 0 && size+att.Size > caps.MaxPDFBytes)
			if !full {
				pages, size = pages+att.Pages, size+att.Size
				continue
			}
			p.asText[att.ID] = true
			if !slices.Contains(p.over, att.Name) {
				p.over = append(p.over, att.Name)
			}
		}
	}
}

// native tells whether the model reads a PDF natively in this request.
func (p *pdfPlan) native(att ports.AttachmentPart) bool {
	return p.reads && !p.asText[att.ID]
}

func (p *pdfPlan) omit(name string) {
	if !slices.Contains(p.omitted, name) {
		p.omitted = append(p.omitted, name)
	}
}

// notices tells, once per Send, which PDFs are read as text over the
// model's limits, and which earlier ones it gets no text of.
func (p *pdfPlan) notices(model string) []Notice {
	var out []Notice
	if !p.overTold && len(p.over) > 0 {
		p.overTold = true
		out = append(out, Notice{Code: errcode.AttachmentPDFAsText, Params: map[string]string{
			"model": model, "names": strings.Join(p.over, ", "),
		}})
	}
	if !p.omittedTold && len(p.omitted) > 0 {
		p.omittedTold = true
		out = append(out, Notice{Code: errcode.AttachmentDocumentsOmitted, Params: map[string]string{
			"model": model, "names": strings.Join(p.omitted, ", "),
		}})
	}
	return out
}
