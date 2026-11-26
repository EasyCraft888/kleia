package agent_test

import (
	"context"
	"testing"

	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/errcode"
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

// notConfigured is a router with no module for any type (E38-4).
type notConfigured struct{}

func (notConfigured) Extract(context.Context, []byte, string) (ports.ExtractedText, error) {
	return ports.ExtractedText{}, errcode.New(errcode.DocumentAnalysisNotConfigured, "type", "pdf")
}

// An earlier PDF or Office document no module of document analysis reads
// reaches the model as its placeholder: the history never refuses a
// request (E38-4).
func TestAnEarlierDocumentNoModuleReadsIsAPlaceholder(t *testing.T) {
	blobs := memBlobs{"p": []byte("%PDF-1.7"), "o": []byte("PK\x03\x04")}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 100_000})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithTextExtractor(notConfigured{}))
	pdf := ports.AttachmentPart{ID: "p", Name: "r.pdf", Kind: ports.AttachmentPDF, MediaType: "application/pdf"}
	docx := ports.AttachmentPart{ID: "o", Name: "l.docx", Kind: ports.AttachmentOffice,
		MediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}
	conv := &ports.Conversation{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Read"}, pdf, docx}}}}
	if err := a.Send(context.Background(), conv, "And now?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	got := userText(t, req, 0)
	if len(got) != 3 || got[1] != agent.Unextracted("r.pdf") || got[2] != agent.UnextractedOffice("l.docx") {
		t.Errorf("%q", got)
	}
}

// An earlier Office document whose text cannot be extracted any more
// reaches the model as its placeholder; a new one is refused instead, and
// a sheet cut to the row limit is recorded with the message (E17-11).
func TestOfficeDocuments(t *testing.T) {
	blobs := memBlobs{"o": []byte("PK\x03\x04"), "s": []byte("PK\x03\x04s")}
	llm := llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 100_000})
	var notices []agent.Notice
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if n, ok := e.(agent.Notice); ok {
			notices = append(notices, n)
		}
	})
	a, _ := agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithHub(hub))
	docx := ports.AttachmentPart{ID: "o", Name: "l.docx", Kind: ports.AttachmentOffice,
		MediaType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}
	conv := &ports.Conversation{Messages: []ports.Message{{Role: ports.RoleUser, Origin: ports.OriginUser, Parts: []ports.Part{ports.TextPart{Text: "Read"}, docx}}}}
	if err := a.Send(context.Background(), conv, "And now?"); err != nil {
		t.Fatal(err)
	}
	req, _ := llm.LastRequest()
	if got := userText(t, req, 0); len(got) != 2 || got[1] != agent.UnextractedOffice("l.docx") {
		t.Errorf("%q", got)
	}
	if len(notices) != 1 || notices[0].Code != errcode.AttachmentOfficeOmitted || notices[0].Params["names"] != "l.docx" {
		t.Errorf("notices %+v", notices)
	}

	llm = llmtest.New(llmtest.Text("ok")).WithCapabilities(ports.Capabilities{ContextWindow: 100_000})
	a, _ = agent.New(llm, nil, agent.Config{}, agent.WithBlobs(blobs), agent.WithTextExtractor(sheetOf("## S\n\n| A |\n| --- |\n| 1 |\n| 2 |\n")),
		agent.WithAttachmentLimits(ports.AttachmentLimits{MaxSheetRows: 1}))
	xlsx := ports.AttachmentPart{ID: "s", Name: "s.xlsx", Kind: ports.AttachmentOffice,
		MediaType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}
	conv = &ports.Conversation{}
	if err := a.Send(context.Background(), conv, "Sum", xlsx); err != nil {
		t.Fatal(err)
	}
	req, _ = llm.LastRequest()
	want := "<file name=\"s.xlsx\">\n## S\n\n| A |\n| --- |\n| 1 |\n\n[sheet \"S\" truncated: 1 of 2 rows]\n</file>"
	if got := userText(t, req, 0); len(got) != 2 || got[1] != want {
		t.Errorf("%q", got)
	}
	stored := conv.Messages[0].Parts[1].(ports.AttachmentPart)
	if len(stored.Sheets) != 1 || stored.Sheets[0] != (ports.SheetCut{Sheet: "S", Shown: 1, Total: 2}) {
		t.Errorf("stored %+v", stored)
	}
}

// sheetOf extracts the same text from every document.
type sheetOf string

func (s sheetOf) Extract(context.Context, []byte, string) (ports.ExtractedText, error) {
	return ports.ExtractedText{Text: string(s)}, nil
}
