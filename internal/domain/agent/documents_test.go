package agent_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// pagesOf extracts the same pages from every PDF.
type pagesOf []string

func (p pagesOf) Extract(context.Context, []byte, string) (ports.ExtractedText, error) {
	return ports.ExtractedText{Pages: p}, nil
}

// A PDF over the size the model reads natively in one request is read as
// text; a choice made over the text budget is dropped for a PDF read
// natively.
func TestPDFsOverTheNativeSizeAreReadAsText(t *testing.T) {
	blobs := memBlobs{"big": []byte("%PDF-big"), "small": []byte("%PDF-s")}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{PDF: true, MaxPDFBytes: 10, ContextWindow: 100_000})
	a, _ := agent.New(llm, nil, agent.Config{Model: "m"}, agent.WithBlobs(blobs), agent.WithTextExtractor(pagesOf{"Hello."}))
	conv := &ports.Conversation{}
	big := ports.AttachmentPart{ID: "big", Name: "big.pdf", Kind: ports.AttachmentPDF, MediaType: "application/pdf", Size: 20}
	small := ports.AttachmentPart{ID: "small", Name: "small.pdf", Kind: ports.AttachmentPDF, MediaType: "application/pdf", Size: 6,
		Derived: &ports.AttachmentDerived{Mode: ports.DerivedTruncated}}
	if err := a.Send(context.Background(), conv, "Read", big, small); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	parts := req.Messages[0].Parts
	if len(parts) != 4 {
		t.Fatalf("parts %+v", parts)
	}
	if text, ok := parts[1].(ports.TextPart); !ok || text.Text != "\n<file name=\"big.pdf\">\n[page 1 of 1]\nHello.\n</file>\n" {
		t.Errorf("big: %+v", parts[1])
	}
	if doc, ok := parts[3].(ports.DocumentPart); !ok || doc.Name != "small.pdf" || string(doc.Data) != "%PDF-s" {
		t.Errorf("small: %+v", parts[3])
	}
	if stored := conv.Messages[0].Parts[2].(ports.AttachmentPart); stored.Derived != nil {
		t.Errorf("stored %+v", stored)
	}
}

// Without an extractor, an earlier PDF reaches a model that reads no PDF
// as its placeholder.
func TestAnEarlierPDFWithoutExtractorIsAPlaceholder(t *testing.T) {
	blobs := memBlobs{"p": []byte("%PDF-1.7")}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 100_000})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs))
	pdf := ports.AttachmentPart{ID: "p", Name: "r.pdf", Kind: ports.AttachmentPDF, MediaType: "application/pdf"}
	conv := &ports.Conversation{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Read"}, pdf}}}}
	if err := a.Send(context.Background(), conv, "And now?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := userText(t, req, 0); len(got) != 2 || got[1] != agent.Unextracted("r.pdf") {
		t.Errorf("%q", got)
	}
}
