package attachment_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

func TestImageTokensFollowTheRuleOfTheProvider(t *testing.T) {
	cases := []struct {
		rule ports.ImageTokenRule
		w, h int
		want int
	}{
		{ports.ImageTokensArea, 1568, 1176, 2459},
		{"", 1568, 1176, 2459},
		{ports.ImageTokensArea, 1, 1, 1},
		// Short side brought down to 768: 1024×768, 2×2 tiles.
		{ports.ImageTokensTiles, 1600, 1200, 85 + 4*170},
		// Fitted in 2048 first: 2048×1024, then 1536×768, 3×2 tiles.
		{ports.ImageTokensTiles, 4096, 2048, 85 + 6*170},
		// Small: one tile, never enlarged.
		{ports.ImageTokensTiles, 300, 200, 85 + 170},
		{ports.ImageTokensTiles, 0, 200, attachment.DefaultImageTokens},
	}
	for _, c := range cases {
		if got := attachment.ImageTokens(c.rule, c.w, c.h); got != c.want {
			t.Errorf("%q %d×%d: %d tokens, want %d", c.rule, c.w, c.h, got, c.want)
		}
	}
}

func TestTokensOfEachKind(t *testing.T) {
	vision := ports.Capabilities{Images: true, PDF: true, MaxImageSide: 1568, ImageTokens: ports.ImageTokensArea, ContextWindow: 200_000}
	textOnly := ports.Capabilities{ContextWindow: 200_000}
	// 1600×1200 fitted in 1568, then in 1.15 MP: 1238×928.
	capped := vision
	capped.MaxImagePixels = 1_150_000
	limited := vision
	limited.MaxPDFPages, limited.MaxPDFBytes = 100, 20<<20
	summary := &ports.AttachmentDerived{Mode: ports.DerivedSummary, Bytes: 400}
	cases := []struct {
		name string
		caps ports.Capabilities
		part ports.AttachmentPart
		want int
	}{
		{"image downscaled to the model", vision, ports.AttachmentPart{Kind: ports.AttachmentImage, Width: 3136, Height: 2352}, 2459},
		{"image over the provider's pixel cap", capped, ports.AttachmentPart{Kind: ports.AttachmentImage, Width: 1600, Height: 1200}, 1532},
		{"image within the provider's pixel cap", capped, ports.AttachmentPart{Kind: ports.AttachmentImage, Width: 1000, Height: 750}, 1000},
		{"native PDF over the page limit", limited, ports.AttachmentPart{Kind: ports.AttachmentPDF, Pages: 150, TextBytes: 5333, Size: 90_000}, 1334},
		{"native PDF over the size limit", limited, ports.AttachmentPart{Kind: ports.AttachmentPDF, Pages: 2, TextBytes: 400, Size: 30 << 20}, 100},
		{"native PDF within the limits", limited, ports.AttachmentPart{Kind: ports.AttachmentPDF, Pages: 100, TextBytes: 400, Size: 90_000}, 150_100},
		{"image of unknown size", vision, ports.AttachmentPart{Kind: ports.AttachmentImage, Size: 1 << 20}, attachment.DefaultImageTokens},
		{"image for a model without vision", textOnly, ports.AttachmentPart{Kind: ports.AttachmentImage, Width: 100, Height: 100}, 20},
		{"native PDF", vision, ports.AttachmentPart{Kind: ports.AttachmentPDF, Pages: 2, TextBytes: 400, Size: 90_000}, 3100},
		{"native PDF of unknown pages", vision, ports.AttachmentPart{Kind: ports.AttachmentPDF, Size: 4000}, 1000},
		{"PDF read as text", textOnly, ports.AttachmentPart{Kind: ports.AttachmentPDF, Pages: 2, TextBytes: 400, Size: 90_000}, 100},
		{"text", textOnly, ports.AttachmentPart{Kind: ports.AttachmentText, TextBytes: 10_000, Size: 10_002}, 2500},
		{"text saved before its length", textOnly, ports.AttachmentPart{Kind: ports.AttachmentText, Size: 4000}, 1000},
		{"text over the budget", textOnly, ports.AttachmentPart{Kind: ports.AttachmentText, TextBytes: 1 << 20}, int(attachment.DefaultMaxTextBytes / 4)},
		{"summary", textOnly, ports.AttachmentPart{Kind: ports.AttachmentText, TextBytes: 1 << 20, Derived: summary}, 100},
		{"extracted text of another kind", textOnly, ports.AttachmentPart{Kind: ports.AttachmentOffice, TextBytes: 800, Size: 30_000}, 200},
		{"audio", textOnly, ports.AttachmentPart{Kind: ports.AttachmentAudio, Size: 400}, 100},
	}
	for _, c := range cases {
		if got := (attachment.Estimator{Caps: c.caps}).Tokens(c.part); got != c.want {
			t.Errorf("%s: %d tokens, want %d", c.name, got, c.want)
		}
	}
}

func TestTextTokensRoundUp(t *testing.T) {
	if attachment.TextTokens(0) != 0 || attachment.TextTokens(1) != 1 || attachment.TextTokens(8) != 2 {
		t.Error("text tokens")
	}
}
