package attachment_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// scriptedExtractor answers the same text or error for every document.
type scriptedExtractor struct {
	text  ports.ExtractedText
	err   error
	calls int
}

func (x *scriptedExtractor) Extract(context.Context, []byte, string) (ports.ExtractedText, error) {
	x.calls++
	return x.text, x.err
}

var pdfPart = ports.AttachmentPart{ID: "p", Name: "report.pdf", MediaType: "application/pdf", Kind: ports.AttachmentPDF}

func codeOf(err error) string {
	if c, ok := errcode.As(err); ok {
		return fmt.Sprintf("%s %v", c.Code, c.Params)
	}
	return fmt.Sprint(err)
}

// docText is the text ReadDocument returns, with the default limits.
func docText(ctx context.Context, x ports.TextExtractor, p ports.AttachmentPart, data []byte) (string, error) {
	doc, err := attachment.ReadDocument(ctx, x, ports.AttachmentLimits{}, p, data)
	return doc.Text, err
}

func TestTheTextOfADocument(t *testing.T) {
	ctx := context.Background()
	textPart := ports.AttachmentPart{Name: "notes.txt", MediaType: "text/plain; charset=utf-8", Kind: ports.AttachmentText}
	if got, err := docText(ctx, nil, textPart, []byte("hello\n")); err != nil || got != "hello\n" {
		t.Errorf("text: %q, %v", got, err)
	}
	if _, err := docText(ctx, nil, textPart, []byte("\x00\x01\x02")); codeOf(err) != "attachment.binary map[name:notes.txt]" {
		t.Errorf("binary: %v", err)
	}
	audio := ports.AttachmentPart{Name: "memo.mp3", Kind: ports.AttachmentAudio}
	if _, err := docText(ctx, &scriptedExtractor{}, audio, nil); codeOf(err) != "attachment.kind_not_supported map[kind:audio name:memo.mp3]" {
		t.Errorf("audio: %v", err)
	}
	if _, err := docText(ctx, nil, pdfPart, nil); codeOf(err) != "attachment.kind_not_supported map[kind:pdf name:report.pdf]" {
		t.Errorf("no extractor: %v", err)
	}
	pages := &scriptedExtractor{text: ports.ExtractedText{Pages: []string{" One. ", "", "Three."}}}
	want := "[page 1 of 3]\nOne.\n\n[page 2 of 3 — no selectable text]\n\n[page 3 of 3]\nThree.\n"
	if got, err := docText(ctx, pages, pdfPart, nil); err != nil || got != want {
		t.Errorf("pages: %q, %v", got, err)
	}
	whole := &scriptedExtractor{text: ports.ExtractedText{Text: "# Title\n"}}
	if got, err := docText(ctx, whole, pdfPart, nil); err != nil || got != "# Title\n" {
		t.Errorf("whole: %q, %v", got, err)
	}
}

func TestTheFailuresOfAnExtraction(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		x    *scriptedExtractor
		want string
	}{
		{&scriptedExtractor{text: ports.ExtractedText{Pages: []string{"", " \n"}}}, "attachment.no_text_layer map[name:report.pdf]"},
		{&scriptedExtractor{err: ports.ErrDocumentEncrypted}, "attachment.encrypted map[name:report.pdf]"},
		{&scriptedExtractor{err: ports.ErrDocumentUnreadable}, "attachment.document_unreadable map[name:report.pdf]"},
		{&scriptedExtractor{err: errors.New("wasm error: unreachable")}, "attachment.document_unreadable map[name:report.pdf]"},
		{&scriptedExtractor{err: errcode.New(errcode.DocumentAnalysisNotConfigured, "type", "pdf")}, "document_analysis.not_configured map[type:pdf]"},
	} {
		if _, err := docText(ctx, tc.x, pdfPart, nil); codeOf(err) != tc.want {
			t.Errorf("%v: %v, want %s", tc.x.err, err, tc.want)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := docText(cancelled, &scriptedExtractor{err: ports.ErrDocumentUnreadable}, pdfPart, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a cancellation is returned as is: %v", err)
	}
}

// An image is read like a PDF, for files.read (E42-46): its recognised
// text, none attachment.no_text_layer; attachments never send one there.
func TestTheTextOfAnImage(t *testing.T) {
	ctx := context.Background()
	image := ports.AttachmentPart{Name: "whiteboard.png", MediaType: "image/png", Kind: ports.AttachmentImage}
	if attachment.IsDocument(image.Kind) {
		t.Error("an image attachment is not read as a document")
	}
	read := &scriptedExtractor{text: ports.ExtractedText{Text: "Sprint goals."}}
	if got, err := docText(ctx, read, image, nil); err != nil || got != "Sprint goals." || read.calls != 1 {
		t.Errorf("text: %q, %v (%d calls)", got, err, read.calls)
	}
	if _, err := docText(ctx, &scriptedExtractor{}, image, nil); codeOf(err) != "attachment.no_text_layer map[name:whiteboard.png]" {
		t.Errorf("a photo: %v", err)
	}
	if _, err := docText(ctx, &scriptedExtractor{err: ports.ErrDocumentUnreadable}, image, nil); codeOf(err) != "attachment.document_unreadable map[name:whiteboard.png]" {
		t.Errorf("unreadable: %v", err)
	}
	if _, err := docText(ctx, nil, image, nil); codeOf(err) != "attachment.kind_not_supported map[kind:image name:whiteboard.png]" {
		t.Errorf("no extractor: %v", err)
	}
}

const pdfBytes = "%PDF-1.7\n%test\n"

func TestAPDFIsInspectedWhenRegistered(t *testing.T) {
	ctx := context.Background()
	limits := func() ports.AttachmentLimits { return ports.AttachmentLimits{MaxPDFPages: 3} }
	keeper := func(x ports.TextExtractor) *attachment.Keeper {
		return attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), limits, attachment.WithTextExtractor(x))
	}
	x := &scriptedExtractor{text: ports.ExtractedText{Pages: []string{"a", "b"}}}
	parts, err := keeper(x).Register(ctx, text("report.pdf", pdfBytes), text("notes.txt", "hello"))
	if err != nil || parts[0].Pages != 2 || parts[1].Pages != 0 || x.calls != 1 {
		t.Fatalf("%+v, %v (%d calls)", parts, err, x.calls)
	}
	// Unreadable: kept, its page count unknown.
	parts, err = keeper(&scriptedExtractor{err: ports.ErrDocumentUnreadable}).Register(ctx, text("odd.pdf", pdfBytes))
	if err != nil || parts[0].Pages != 0 || parts[0].Kind != ports.AttachmentPDF {
		t.Errorf("unreadable: %+v, %v", parts, err)
	}
	// No module reads PDFs: kept for a model that reads them natively.
	notConfigured := &scriptedExtractor{err: errcode.New(errcode.DocumentAnalysisNotConfigured, "type", "pdf")}
	if parts, err := keeper(notConfigured).Register(ctx, text("plain.pdf", pdfBytes)); err != nil || parts[0].Pages != 0 {
		t.Errorf("not configured: %+v, %v", parts, err)
	}
	if _, err := keeper(&scriptedExtractor{err: ports.ErrDocumentEncrypted}).Register(ctx, text("secret.pdf", pdfBytes)); codeOf(err) != "attachment.encrypted map[name:secret.pdf]" {
		t.Errorf("encrypted: %v", err)
	}
	long := &scriptedExtractor{text: ports.ExtractedText{Pages: make([]string, 4)}}
	if _, err := keeper(long).Register(ctx, text("manual.pdf", pdfBytes)); codeOf(err) != "attachment.too_many_pages map[limit:3 name:manual.pdf pages:4]" {
		t.Errorf("too many pages: %v", err)
	}
	// No extractor: the page count is unknown.
	plain := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), nil)
	if parts, err := plain.Register(ctx, text("report.pdf", pdfBytes)); err != nil || parts[0].Pages != 0 {
		t.Errorf("no extractor: %+v, %v", parts, err)
	}
}

func TestTheTextOfARegisteredPDF(t *testing.T) {
	ctx := context.Background()
	x := &scriptedExtractor{text: ports.ExtractedText{Pages: []string{"Only page."}}}
	k := attachment.NewKeeper(newMemConvs(), newLockedBlobs(time.Now()), nil, attachment.WithTextExtractor(x))
	parts, err := k.Register(ctx, text("report.pdf", pdfBytes))
	if err != nil {
		t.Fatal(err)
	}
	got, err := k.Text(ctx, ports.AttachmentRef{ID: parts[0].ID, Name: "report.pdf"})
	if err != nil || got != "[page 1 of 1]\nOnly page.\n" {
		t.Errorf("%q, %v", got, err)
	}
	if attachment.DefaultLimits().MaxPDFPages != attachment.DefaultMaxPDFPages || attachment.EffectiveLimits(ports.AttachmentLimits{}).MaxPDFPages != 500 {
		t.Error("the page limit has a default")
	}
}
