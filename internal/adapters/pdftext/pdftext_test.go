package pdftext

import (
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestSplitPages(t *testing.T) {
	if got := splitPages("a\fb\f"); len(got) != 2 || got[1] != "b" {
		t.Fatalf("%q", got)
	}
	if got := splitPages("only"); len(got) != 1 {
		t.Fatalf("%q", got)
	}
}

func TestErrors(t *testing.T) {
	if !errors.Is(popplerError(ports.ProcessResult{ExitCode: 3}), ports.ErrDocumentEncrypted) {
		t.Fatal("3 is a password")
	}
	if !errors.Is(popplerError(ports.ProcessResult{ExitCode: 1}), ports.ErrDocumentUnreadable) {
		t.Fatal("1 is unreadable")
	}
	if !errors.Is(ocrError("ocrmypdf", ports.ProcessResult{ExitCode: 8}), ports.ErrDocumentEncrypted) {
		t.Fatal("ocrmypdf 8 is encrypted")
	}
	if !errors.Is(ocrError("tesseract", ports.ProcessResult{ExitCode: 1, Stderr: []byte("Failed loading language 'x'")}), ports.ErrOCRLanguage) {
		t.Fatal("language")
	}
	if !errors.Is(missing("x", errors.New("disk")), ports.ErrBinaryMissing) {
		t.Fatal("missing")
	}
}

func TestPageRangeSpec(t *testing.T) {
	for want, r := range map[string]ports.PageRange{"": {}, "2-5": {First: 2, Last: 5}, "3-": {First: 3}, "1-4": {Last: 4}} {
		if got := r.Spec(); got != want {
			t.Errorf("%+v: %q, want %q", r, got, want)
		}
	}
}

func TestEnvironment(t *testing.T) {
	got := environment(func() []string { return []string{"PATH=/bin", "OPENAI_API_KEY=x", "TESSDATA_PREFIX=/t"} })
	if len(got) != 2 {
		t.Fatalf("%v", got)
	}
}
