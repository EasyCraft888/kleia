// Package pdftext reads the text of PDF files and runs OCR for the pdf
// module (E13-5, ADR 0055): ports.PDFReader and ports.OCR.
//
// The text layer is read by poppler's pdftotext when it is installed, the
// best extractor of the three Kleia can reach, and by the embedded
// extractor (docextract) otherwise. OCR runs tesseract on an image and
// ocrmypdf on a scanned PDF. Every program is run through the runner of the
// CLI tools: no shell, a scrubbed environment, a timeout, a capped output.
package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// MaxPDFBytes is the largest PDF the embedded extractor reads.
const MaxPDFBytes = 64 << 20

// maxOutput caps what a program's output keeps: the text of the pages.
const maxOutput = 4 << 20

// env are the variables the programs get.
var env = []string{"PATH", "HOME", "USERPROFILE", "LANG", "LC_ALL", "TESSDATA_PREFIX", "TMPDIR", "TEMP", "TMP", "SystemRoot"}

// Deps are the reader's dependencies.
type Deps struct {
	Runner  ports.ProcessRunner
	Locator ports.BinaryLocator
	// Embedded reads a PDF when pdftotext is not installed.
	Embedded ports.TextExtractor
	// Environ is Kleia's environment; nil: os.Environ.
	Environ func() []string
}

// Reader is ports.PDFReader and ports.OCR.
type Reader struct{ d Deps }

// New returns the reader.
func New(d Deps) *Reader { return &Reader{d: d} }

// ReadPDF implements ports.PDFReader.
func (r *Reader) ReadPDF(ctx context.Context, path string, pages ports.PageRange) (ports.PDFText, error) {
	if exe, err := r.d.Locator.Locate("pdftotext"); err == nil {
		return r.poppler(ctx, exe, path, pages)
	}
	return r.embedded(ctx, path, pages)
}

func (r *Reader) poppler(ctx context.Context, exe, path string, pages ports.PageRange) (ports.PDFText, error) {
	args := []string{"-layout", "-enc", "UTF-8"}
	if pages.First > 0 {
		args = append(args, "-f", strconv.Itoa(pages.First))
	}
	if pages.Last > 0 {
		args = append(args, "-l", strconv.Itoa(pages.Last))
	}
	args = append(args, path, "-")
	res, err := r.run(ctx, exe, args, filepath.Dir(path))
	if err != nil {
		return ports.PDFText{}, err
	}
	if res.ExitCode != 0 {
		return ports.PDFText{}, popplerError(res)
	}
	first := max(pages.First, 1)
	return ports.PDFText{Pages: splitPages(string(res.Stdout)), First: first, Truncated: res.Truncated, Extractor: "pdftotext"}, nil
}

// popplerError reads pdftotext's exit status: 1 a file it cannot open, 3 a
// permission (an encrypted file).
func popplerError(res ports.ProcessResult) error {
	if res.ExitCode == 3 || bytes.Contains(bytes.ToLower(res.Stderr), []byte("incorrect password")) {
		return fmt.Errorf("pdftext: %w", ports.ErrDocumentEncrypted)
	}
	return fmt.Errorf("pdftext: exit %d: %w", res.ExitCode, ports.ErrDocumentUnreadable)
}

func (r *Reader) embedded(ctx context.Context, path string, pages ports.PageRange) (ports.PDFText, error) {
	if r.d.Embedded == nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: no extractor: %w", ports.ErrDocumentUnreadable)
	}
	info, err := os.Stat(path)
	if err != nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: %w", err)
	}
	if info.Size() > MaxPDFBytes {
		return ports.PDFText{}, fmt.Errorf("pdftext: %d bytes: %w", info.Size(), ports.ErrDocumentTooLarge)
	}
	data, err := os.ReadFile(path) //nolint:gosec // checked by the module's fsguard
	if err != nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: %w", err)
	}
	text, err := r.d.Embedded.Extract(ctx, data, "application/pdf")
	if err != nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: %w", err)
	}
	all := text.Pages
	first := max(pages.First, 1)
	last := len(all)
	if pages.Last > 0 && pages.Last < last {
		last = pages.Last
	}
	if first > len(all) {
		return ports.PDFText{First: first, Extractor: "embedded", PageCount: len(all)}, nil
	}
	return ports.PDFText{Pages: all[first-1 : last], First: first, Extractor: "embedded", PageCount: len(all)}, nil
}

// OCRImage implements ports.OCR: tesseract prints the text of an image.
func (r *Reader) OCRImage(ctx context.Context, path, language string) (string, error) {
	exe, err := r.d.Locator.Locate("tesseract")
	if err != nil {
		return "", missing("tesseract", err)
	}
	res, err := r.run(ctx, exe, []string{path, "stdout", "-l", language}, filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", ocrError("tesseract", res)
	}
	return string(res.Stdout), nil
}

// OCRPDF implements ports.OCR: ocrmypdf adds a text layer to the pages,
// written to out (a temporary file when out is empty), and its sidecar is
// the text.
func (r *Reader) OCRPDF(ctx context.Context, path, language string, pages ports.PageRange, out string) (ports.PDFText, error) {
	exe, err := r.d.Locator.Locate("ocrmypdf")
	if err != nil {
		return ports.PDFText{}, missing("ocrmypdf", err)
	}
	work, err := os.MkdirTemp("", "kleia-ocr-")
	if err != nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	if out == "" {
		out = filepath.Join(work, "out.pdf")
	}
	sidecar := filepath.Join(work, "text.txt")
	args := []string{"-l", language, "--skip-text", "--sidecar", sidecar}
	if p := pages.Spec(); p != "" {
		args = append(args, "--pages", p)
	}
	args = append(args, "--", path, out)
	res, err := r.run(ctx, exe, args, work)
	if err != nil {
		return ports.PDFText{}, err
	}
	if res.ExitCode != 0 {
		return ports.PDFText{}, ocrError("ocrmypdf", res)
	}
	text, err := os.ReadFile(sidecar) //nolint:gosec // our temporary folder
	if err != nil {
		return ports.PDFText{}, fmt.Errorf("pdftext: sidecar: %w", ports.ErrDocumentUnreadable)
	}
	return ports.PDFText{Pages: splitPages(string(text)), First: max(pages.First, 1), Extractor: "ocrmypdf"}, nil
}

func (r *Reader) run(ctx context.Context, exe string, args []string, dir string) (ports.ProcessResult, error) {
	res, err := r.d.Runner.Run(ctx, ports.ProcessRequest{Path: exe, Args: args, Dir: dir, Env: environment(r.d.Environ), MaxOutput: maxOutput})
	if err != nil {
		if ctx.Err() != nil {
			return ports.ProcessResult{}, fmt.Errorf("pdftext: %w", ctx.Err())
		}
		return ports.ProcessResult{}, fmt.Errorf("pdftext: %w", err)
	}
	return res, nil
}

// ocrError reads an OCR program's failure: an unknown language is its own
// error; ocrmypdf's 6 is "the PDF already has text", 8 an encrypted PDF.
func ocrError(program string, res ports.ProcessResult) error {
	lower := bytes.ToLower(res.Stderr)
	switch {
	case bytes.Contains(lower, []byte("failed loading language")), bytes.Contains(lower, []byte("language data")),
		bytes.Contains(lower, []byte("is not installed")) && bytes.Contains(lower, []byte("language")):
		return fmt.Errorf("pdftext: %s: %w", program, ports.ErrOCRLanguage)
	case program == "ocrmypdf" && res.ExitCode == 8:
		return fmt.Errorf("pdftext: %w", ports.ErrDocumentEncrypted)
	default:
		return fmt.Errorf("pdftext: %s exit %d: %w", program, res.ExitCode, ports.ErrDocumentUnreadable)
	}
}

func missing(program string, err error) error {
	if errors.Is(err, ports.ErrBinaryMissing) {
		return fmt.Errorf("pdftext: %s: %w", program, err)
	}
	return fmt.Errorf("pdftext: %s: %w: %w", program, ports.ErrBinaryMissing, err)
}

// splitPages cuts a text at its form feeds, one per page; the empty piece
// after the last one is not a page.
func splitPages(text string) []string {
	pages := strings.Split(text, "\f")
	if len(pages) > 1 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1]
	}
	return pages
}

func environment(environ func() []string) []string {
	if environ == nil {
		environ = os.Environ
	}
	out := []string{}
	for _, kv := range environ() {
		name, _, _ := strings.Cut(kv, "=")
		for _, n := range env {
			if n == name {
				out = append(out, kv)
			}
		}
	}
	return out
}
