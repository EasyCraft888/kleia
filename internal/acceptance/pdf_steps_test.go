package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
)

// PDF steps (E17-10), on the world of the send steps. The PDFs of the
// scenarios are described in a comment line of their bytes, and read by a
// fake extractor: Kleia embeds no reader (E38-18), a real PDF is read by
// the module of its type (docling, the Kleia toolkit…).

// pdfHeader is the line describing a PDF of the scenarios.
const pdfHeader = "%kleia-test-pdf"

var pdfDesc = regexp.MustCompile(`^(scanned )?PDF of (\d+) pages?(?: whose page (\d+) is scanned)?$`)

// pdfContent is the bytes of a described PDF: "PDF of 3 pages", "PDF of 3
// pages whose page 2 is scanned", "scanned PDF of 2 pages", "PDF protected
// by a password".
func pdfContent(desc string) ([]byte, bool) {
	if desc == "PDF protected by a password" {
		return []byte("%PDF-1.7\n" + pdfHeader + " encrypted\n%%EOF\n"), true
	}
	m := pdfDesc.FindStringSubmatch(desc)
	if m == nil {
		return nil, false
	}
	scanned := m[3]
	if scanned == "" {
		scanned = "none"
	}
	if m[1] != "" {
		scanned = "all"
	}
	return []byte(fmt.Sprintf("%%PDF-1.7\n%s pages=%s scanned=%s\n%%%%EOF\n", pdfHeader, m[2], scanned)), true
}

// fakeExtractor reads the PDFs of the scenarios: page i holds "Text of
// page i.", a scanned page nothing; and their office documents
// (fakeOffice). Any other content is unreadable.
type fakeExtractor struct{}

func (fakeExtractor) Extract(_ context.Context, data []byte, _ string) (ports.ExtractedText, error) {
	if text, ok, err := fakeOffice(data); ok {
		return text, err
	}
	_, line, ok := bytes.Cut(data, []byte(pdfHeader+" "))
	if !ok {
		return ports.ExtractedText{}, ports.ErrDocumentUnreadable
	}
	line, _, _ = bytes.Cut(line, []byte("\n"))
	if string(line) == "encrypted" {
		return ports.ExtractedText{}, ports.ErrDocumentEncrypted
	}
	var n int
	var scanned string
	if _, err := fmt.Sscanf(string(line), "pages=%d scanned=%s", &n, &scanned); err != nil {
		return ports.ExtractedText{}, ports.ErrDocumentUnreadable
	}
	pages := make([]string, n)
	for i := range pages {
		if scanned != "all" && scanned != strconv.Itoa(i+1) {
			pages[i] = fmt.Sprintf("Text of page %d.", i+1)
		}
	}
	return ports.ExtractedText{Pages: pages}, nil
}

var pdfPageCount = regexp.MustCompile(pdfHeader + ` pages=(\d+)`)

// pdfPages is the page count of a PDF of the scenarios.
func pdfPages(data []byte) (int, error) {
	m := pdfPageCount.FindSubmatch(data)
	if m == nil {
		return 0, errors.New("not a PDF of the scenarios")
	}
	return strconv.Atoi(string(m[1]))
}

// pagedText is the text the model reads of a PDF of n pages of the
// scenarios, written by hand.
func pagedText(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[page %d of %d]\nText of page %d.\n", i, n, i)
	}
	return b.String()
}

// sentDocument tells whether the parts hold the PDF of a file as a
// document, after its label.
func (w *sendWorld) sentDocument(parts []ports.Part, name string) bool {
	for i, p := range parts {
		if t, ok := p.(ports.TextPart); ok && t.Text == "[pdf: "+name+"]" && i+1 < len(parts) {
			doc, ok := parts[i+1].(ports.DocumentPart)
			return ok && doc.Name == name && doc.MediaType == "application/pdf" && bytes.Equal(doc.Data, w.contents[name])
		}
	}
	return false
}

func pdfSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the interface receives the PDF "([^"]+)" of (\d+) pages(, without selectable text)?$`, func(name string, pages int, noText string) error {
		w := world()
		if w.regErr != nil {
			return w.regErr
		}
		if len(w.infos) != 1 {
			return fmt.Errorf("received %+v", w.infos)
		}
		got := w.infos[0]
		if got.Name != name || got.Kind != "pdf" || got.MediaType != "application/pdf" || got.Pages != pages ||
			got.NoText != (noText != "") || got.Overflow != nil {
			return fmt.Errorf("received %+v", got)
		}
		return nil
	})
	step(sc, `^the interface receives the PDF "([^"]+)" of (\d+) pages, its text of (\d+) bytes over the text budget of (\d+) bytes, with (\d+) lines of which (\d+) fit$`,
		func(name string, pages int, size, limit int64, lines, kept int) error {
			w := world()
			if w.regErr != nil {
				return w.regErr
			}
			got := w.infos[0]
			want := wails.TextOverflow{Size: size, Limit: limit, Lines: lines, KeptLines: kept}
			if got.Name != name || got.Pages != pages || got.Overflow == nil || *got.Overflow != want {
				return fmt.Errorf("received %+v (overflow %+v), want %+v", got, got.Overflow, want)
			}
			return nil
		})
	step(sc, `^the model reads PDFs natively(?:, at most (\d+) pages per request)?$`, func(pages string) {
		limit, _ := strconv.Atoi(pages)
		world().llm.WithCapabilities(ports.Capabilities{Tools: true, PDF: true, MaxPDFPages: limit, ContextWindow: 200_000})
	})
	step(sc, `^the attachment settings allow (\d+) pages per PDF$`, func(pages int) {
		world().limits.MaxPDFPages = pages
	})
	step(sc, `^the model reads "([^"]+)", then the PDF "([^"]+)" as a document$`, func(text, name string) error {
		w := world()
		if w.sendErr != nil {
			return w.sendErr
		}
		parts, err := w.lastUserParts()
		if err != nil {
			return err
		}
		if len(parts) != 3 || !w.sentDocument(parts, name) {
			return fmt.Errorf("the model reads %+v", parts)
		}
		if t, ok := parts[0].(ports.TextPart); !ok || t.Text != text {
			return fmt.Errorf("the model reads %+v", parts)
		}
		return nil
	})
	step(sc, `^"([^"]+)" reaches the model as a document$`, func(name string) error {
		w := world()
		parts, err := w.lastUserParts()
		if err != nil {
			return err
		}
		if !w.sentDocument(parts, name) {
			return fmt.Errorf("no document %s in %+v", name, parts)
		}
		return nil
	})
	step(sc, `^"([^"]+)" reaches the model as its extracted text$`, func(name string) error {
		w := world()
		parts, err := w.lastUserParts()
		if err != nil {
			return err
		}
		n, err := pdfPages(w.contents[name])
		if err != nil {
			return err
		}
		want := block(name, pagedText(n))
		for _, p := range parts {
			if t, ok := p.(ports.TextPart); ok && strings.TrimSpace(t.Text) == want {
				return nil
			}
		}
		return fmt.Errorf("no text of %s in %+v", name, parts)
	})
	step(sc, `^the model reads "([^"]+)", then "([^"]+)" truncated to its first (\d+) lines with the marker "([^"]+)"$`, func(text, name string, kept int, marker string) error {
		w := world()
		full, err := officeFullText(w.contents[name])
		if err != nil {
			n, perr := pdfPages(w.contents[name])
			if perr != nil {
				return errors.Join(err, perr)
			}
			full = pagedText(n)
		}
		lines := strings.SplitAfter(full, "\n")
		if len(lines) < kept {
			return errors.New("fewer lines than kept")
		}
		return w.reads(text, truncatedBlock(name, strings.Join(lines[:kept], ""), marker))
	})
}
