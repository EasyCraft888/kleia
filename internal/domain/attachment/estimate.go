package attachment

import (
	"math"

	"github.com/easycraft/kleia/internal/domain/attachment/imageprep"
	"github.com/easycraft/kleia/internal/ports"
)

// The estimate of the tokens of an attachment (E17-15): approximate, from
// its metadata only, so the composer, the conversation summary and the
// context warning count it the same way. The real counts are the
// provider's, once the message is sent.
const (
	// PDFPageTokens is what one page of a PDF read natively counts, its
	// text aside: providers read each page as an image too.
	PDFPageTokens = 1500
	// DefaultImageTokens is what an image of unknown size counts.
	DefaultImageTokens = 1500
	// placeholderTokens is what the text read in place of an attachment
	// the model does not get counts (agent.Unreadable).
	placeholderTokens = 20
)

// The constants of the OpenAI rule (ports.ImageTokensTiles).
const (
	tileSide     = 512
	tileTokens   = 170
	tilesBase    = 85
	tilesMaxSide = 2048
	tilesShort   = 768
	// areaPerToken is the pixels a token holds by the Anthropic rule.
	areaPerToken = 750
)

// TextTokens estimates the tokens of a text of n bytes: ports.TextTokens,
// the estimate the toolkit gateway shares (ADR 0098).
func TextTokens(n int64) int {
	return ports.TextTokens(n)
}

// ImageTokens estimates the tokens of a w×h image as it is sent, by the
// rule of the provider; an unknown rule is ImageTokensArea.
func ImageTokens(rule ports.ImageTokenRule, w, h int) int {
	if w <= 0 || h <= 0 {
		return DefaultImageTokens
	}
	if rule != ports.ImageTokensTiles {
		return max((w*h+areaPerToken-1)/areaPerToken, 1)
	}
	w, h = imageprep.PreparedSize(w, h, imageprep.Limits{MaxSide: tilesMaxSide})
	if short := min(w, h); short > tilesShort {
		w, h = (w*tilesShort+short/2)/short, (h*tilesShort+short/2)/short
	}
	tiles := ((w + tileSide - 1) / tileSide) * ((h + tileSide - 1) / tileSide)
	return tilesBase + tileTokens*tiles
}

// Estimator estimates the tokens of attachments for a model: its
// capabilities, and the attachment limits of the settings (the text
// budget).
type Estimator struct {
	Caps   ports.Capabilities
	Limits ports.AttachmentLimits
}

// Tokens estimates what an attachment counts in a request to the model, as
// the agent resolves it:
//   - an image, by the provider's rule on its size once prepared for the
//     model (downscaled to MaxImageSide, then to MaxImagePixels); its
//     placeholder for a model that reads no images;
//   - a PDF the model reads natively (within its PDF limits),
//     PDFPageTokens a page plus its text; over them, as a document read as
//     text;
//   - a document read as text (a text file, a PDF or any document whose
//     text is extracted), its text within the text budget, or its summary
//     when the user chose it;
//   - anything else, its size.
//
// A size or a text length unknown (a message saved before E17-15) falls
// back on the size of the file.
func (e Estimator) Tokens(p ports.AttachmentPart) int {
	switch {
	case p.Kind == ports.AttachmentImage && !e.Caps.Images:
		return placeholderTokens
	case p.Kind == ports.AttachmentImage:
		if p.Width <= 0 || p.Height <= 0 {
			return DefaultImageTokens
		}
		w, h := imageprep.PreparedSize(p.Width, p.Height, imageprep.Limits{MaxSide: e.Caps.MaxImageSide})
		w, h = withinPixels(w, h, e.Caps.MaxImagePixels)
		return ImageTokens(e.Caps.ImageTokens, w, h)
	case p.Kind == ports.AttachmentPDF && e.readsNatively(p) && p.Pages > 0:
		return p.Pages*PDFPageTokens + TextTokens(p.TextBytes)
	case p.Kind == ports.AttachmentPDF && e.readsNatively(p):
		return TextTokens(p.Size)
	case IsDocument(p.Kind) || p.TextBytes > 0:
		return e.textTokens(p)
	}
	return TextTokens(p.Size)
}

// readsNatively tells whether the model reads a PDF natively: it reads PDFs,
// and this one is within its limits (zero: none). Over them, the agent
// sends its text (agent.pdfPlan), and so it is counted.
func (e Estimator) readsNatively(p ports.AttachmentPart) bool {
	return e.Caps.PDF && (e.Caps.MaxPDFPages <= 0 || p.Pages <= e.Caps.MaxPDFPages) &&
		(e.Caps.MaxPDFBytes <= 0 || p.Size <= e.Caps.MaxPDFBytes)
}

// withinPixels downscales a w×h image to at most pixels, its aspect ratio
// kept, as the provider does before counting it (zero: no cap).
func withinPixels(w, h, pixels int) (int, int) {
	if pixels <= 0 || w*h <= pixels {
		return w, h
	}
	s := math.Sqrt(float64(pixels) / float64(w*h))
	return max(int(float64(w)*s), 1), max(int(float64(h)*s), 1)
}

// textTokens is what a document read as text counts: its summary, or its
// text cut to the budget.
func (e Estimator) textTokens(p ports.AttachmentPart) int {
	if d := p.Derived; d != nil && d.Mode == ports.DerivedSummary && d.Bytes > 0 {
		return TextTokens(d.Bytes)
	}
	n := p.TextBytes
	if n <= 0 {
		n = p.Size
	}
	return TextTokens(min(n, TextBudget(e.Limits, e.Caps.ContextWindow)))
}
