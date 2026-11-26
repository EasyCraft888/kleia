package files

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// pdfData is the head of a PDF, with the binary comment that keeps it from
// being taken for a text file.
const pdfData = "%PDF-1.7\n%\xe2\xe3\xcf\xd3\n1 0 obj\n"

// extractor answers the same text or error for every document.
type extractor struct {
	text  ports.ExtractedText
	err   error
	calls int
}

func (x *extractor) Extract(context.Context, []byte, string) (ports.ExtractedText, error) {
	x.calls++
	return x.text, x.err
}

func codeOf(err error) string {
	if c, ok := errcode.As(err); ok {
		return string(c.Code)
	}
	return ""
}

func TestReadConvertsADocument(t *testing.T) {
	f := newFixture(t)
	path := f.write(t, "report.pdf", pdfData)
	x := &extractor{text: ports.ExtractedText{Pages: []string{"Annual report."}}}
	f.deps.Extractor = x
	res, out := f.read(t, `{"path":"report.pdf"}`)
	want := "[page 1 of 1]\nAnnual report.\n"
	if res.Status != command.StatusSuccess || res.Output.Text != want || res.Untrusted || x.calls != 1 {
		t.Fatalf("%+v (%d calls)", res, x.calls)
	}
	if out != (ReadResult{Path: path, Size: int64(len(pdfData)), Content: want, TextSize: int64(len(want))}) {
		t.Errorf("%+v", out)
	}
	// The preview stays text only: no document goes to the extractor.
	if _, err := f.deps.Preview(path); !errors.Is(err, ErrNotText) || x.calls != 1 {
		t.Errorf("preview: %v (%d calls)", err, x.calls)
	}
}

func TestReadCapsTheTextOfADocument(t *testing.T) {
	f := newFixture(t)
	f.write(t, "long.pdf", pdfData)
	long := strings.Repeat("a", MaxReadBytes-1) + "é" + "tail"
	f.deps.Extractor = &extractor{text: ports.ExtractedText{Text: long}}
	res, out := f.read(t, `{"path":"long.pdf"}`)
	if res.Status != command.StatusSuccess || !out.Truncated || len(out.Content) != MaxReadBytes-1 {
		t.Fatalf("%v truncated=%v len=%d", res.Status, out.Truncated, len(out.Content))
	}
	note := "[Truncated: only the first 262143 of 262149 bytes are shown.]"
	if out.TextSize != int64(len(long)) || !strings.HasSuffix(res.Output.Text, note) {
		t.Errorf("text size %d, end %q", out.TextSize, res.Output.Text[len(res.Output.Text)-70:])
	}
}

func TestReadRefusesADocumentItCannotConvert(t *testing.T) {
	f := newFixture(t)
	f.write(t, "report.pdf", pdfData)
	f.write(t, "photos.zip", "PK\x03\x04\x14\x00\x00\x00\x00\x00")
	res, _ := f.read(t, `{"path":"report.pdf"}`)
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, noReaderReason) ||
		res.Error == nil || res.Error.Code != errcode.FilesDocumentNoReader || res.Error.Params["type"] != "" {
		t.Errorf("no extractor: %+v", res)
	}
	x := &extractor{}
	f.deps.Extractor = x
	res, _ = f.read(t, `{"path":"photos.zip"}`)
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, "binary file: this format cannot be read") || x.calls != 0 {
		t.Errorf("archive: %+v", res)
	}
	f.write(t, "scan.pdf", pdfData+strings.Repeat("x", 1<<20))
	f.settings.Attachments.MaxFileBytes = 1 << 19
	res, _ = f.read(t, `{"path":"scan.pdf"}`)
	if res.Error == nil || res.Error.Code != errcode.FilesDocumentTooLarge || res.Error.Params["limit"] != "0.5" || x.calls != 0 {
		t.Errorf("too large: %+v", res)
	}
}

// Each attachment failure whose text speaks of an attachment is re-coded
// for a file read; the inner cause is still found.
func TestDocumentErrorRecodesAttachmentFailures(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		inner  error
		want   errcode.Code
		params map[string]string
		note   string // the start of the text the model reads
	}{
		{errcode.New(errcode.AttachmentTooLarge, "name", "a.pdf", "size", "3", "limit", "26214400"), nil,
			errcode.FilesDocumentTooLarge, map[string]string{"name": "doc.pdf", "limit": "25"}, "document: "},
		{errcode.Wrap(errcode.AttachmentEncrypted, ports.ErrDocumentEncrypted, "name", "a.pdf"), ports.ErrDocumentEncrypted,
			errcode.FilesDocumentEncrypted, map[string]string{"name": "doc.pdf"}, unreadableReason},
		{errcode.New(errcode.AttachmentNoTextLayer, "name", "a.pdf"), nil,
			errcode.FilesDocumentNoText, map[string]string{"name": "doc.pdf"}, unreadableReason},
		{errcode.Wrap(errcode.AttachmentOfficeUnreadable, ports.ErrDocumentUnreadable, "name", "a.pdf"), ports.ErrDocumentUnreadable,
			errcode.FilesDocumentUnreadable, map[string]string{"name": "doc.pdf"}, unreadableReason},
		{errcode.Wrap(errcode.AttachmentDocumentUnreadable, ports.ErrDocumentUnreadable, "name", "a.pdf"), ports.ErrDocumentUnreadable,
			errcode.FilesDocumentUnreadable, map[string]string{"name": "doc.pdf"}, unreadableReason},
		{errcode.New(errcode.DocumentAnalysisNotConfigured, "type", "image"), nil,
			errcode.FilesDocumentNoReader, map[string]string{"name": "doc.pdf", "type": "image"}, noReaderReason},
	} {
		err := documentError("doc.pdf", tc.cause)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != tc.want || len(coded.Params) != len(tc.params) {
			t.Errorf("%v: %v", tc.cause, err)
			continue
		}
		for k, v := range tc.params {
			if coded.Params[k] != v {
				t.Errorf("%v: %s = %q, want %q", tc.cause, k, coded.Params[k], v)
			}
		}
		if !errors.Is(err, tc.cause) || (tc.inner != nil && !errors.Is(err, tc.inner)) {
			t.Errorf("%v: the inner cause is lost: %v", tc.cause, err)
		}
		if !strings.HasPrefix(err.Error(), tc.note) {
			t.Errorf("%s: the model reads %q, want it to start with %q", tc.want, err, tc.note)
		}
	}
}

// A document over what its module takes stays document_analysis.too_large,
// although attachment.ReadDocument wraps it in attachment.document_unreadable.
func TestReadKeepsADocumentOverTheModuleLimit(t *testing.T) {
	f := newFixture(t)
	f.write(t, "manual.pdf", pdfData)
	f.deps.Extractor = &extractor{err: errcode.Wrap(errcode.DocumentAnalysisTooLarge, ports.ErrDocumentUnreadable, "limit", "300", "unit", "pages")}
	res, _ := f.read(t, `{"path":"manual.pdf"}`)
	if res.Status != command.StatusFailed || res.Error == nil || res.Error.Code != errcode.DocumentAnalysisTooLarge ||
		res.Error.Params["limit"] != "300" || res.Error.Params["unit"] != "pages" {
		t.Errorf("%+v (error %+v)", res, res.Error)
	}
}

func TestDocumentErrorPassesOtherFailuresThrough(t *testing.T) {
	plain := errors.New("module crashed")
	for _, err := range []error{plain, context.Canceled} {
		if got := documentError("doc.pdf", err); got != err { //nolint:errorlint // the very same error
			t.Errorf("%v became %v", err, got)
		}
	}
	if codeOf(documentError("doc.pdf", plain)) != "" {
		t.Error("an uncoded failure stays uncoded")
	}
	if mebibytes("x") != "x" {
		t.Error("an unreadable limit is kept as is")
	}
}
