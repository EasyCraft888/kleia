package docextract_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/docextract"
	"github.com/easycraft/kleia/internal/ports"
)

// The six Office formats are extracted by the real module, as Markdown
// (ADR 0014): headings, lists and tables for a document, one "## <sheet>"
// table per sheet of values for a spreadsheet, one "## Slide n: <title>"
// section with its notes after "Notes:" for a presentation.
func TestOfficeDocumentsAreExtractedAsMarkdown(t *testing.T) {
	for _, tc := range []struct {
		file, mediaType string
		want, absent    []string
	}{
		{
			"report.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
			[]string{"# Quarterly report\n", "- First point\n- Second point\n", "1. Step one\n2. Step two\n",
				"| Region | Q1 | Q2 |\n| --- | --- | --- |\n| North | 10 | 12 |\n", "## Details\n", "Closing paragraph."},
			// The embedded spreadsheet and the picture are not read.
			[]string{"EMBEDDED-SECRET", "inside the object", "data:image", "PNG"},
		},
		{
			"notes.odt", "application/vnd.oasis.opendocument.text",
			[]string{"# Meeting notes\n", "- Hire\n- Ship\n", "| Who | What |\n| --- | --- |\n| Ana | Budget |\n", "## Next\n"},
			nil,
		},
		{
			"budget.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			// A single sheet under its name; the values Excel computed.
			[]string{"## Budget\n", "| Item | Qty | Price | Total |\n", "| Pens | 3 | 1.5 | 4.5 |\n", "| Books | 2 | 10 | 20 |\n"},
			// Not the formulas, not the hidden sheet.
			[]string{"B2*C2", "=", "HIDDEN-SHEET", "Secret"},
		},
		{
			"accounts.ods", "application/vnd.oasis.opendocument.spreadsheet",
			[]string{"## Income\n", "| Month | Amount |\n", "| Sum | 250 |\n", "## People\n", "| Ana |\n"},
			[]string{"SUM(", "of:"},
		},
		{
			"deck.pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation",
			[]string{"## Slide 1: Roadmap\n", "- Ship attachments\n- Ship search\n", "Notes:\n\nMention the deadline.",
				"## Slide 2\n\nA slide without a title"},
			[]string{"> "},
		},
		{
			"talk.odp", "application/vnd.oasis.opendocument.presentation",
			[]string{"## Slide 1: Welcome\n", "Agenda item", "Notes:\n\nSmile.", "## Slide 2\n\nUntitled slide body"},
			[]string{"> "},
		},
	} {
		t.Run(tc.file, func(t *testing.T) {
			got, err := extractor(t).Extract(context.Background(), read(t, tc.file), tc.mediaType)
			if err != nil {
				t.Fatal(err)
			}
			if got.Pages != nil {
				t.Errorf("pages %q: an Office document is one text", got.Pages)
			}
			for _, w := range tc.want {
				if !strings.Contains(got.Text, w) {
					t.Errorf("no %q in:\n%s", w, got.Text)
				}
			}
			for _, a := range tc.absent {
				if strings.Contains(got.Text, a) {
					t.Errorf("%q in:\n%s", a, got.Text)
				}
			}
		})
	}
}

// An archive entry declaring more than the module's limit is refused by
// it before anything is inflated; one that inflates past the memory of an
// extraction stops the module: unreadable either way, Kleia goes on.
func TestADecompressionBombIsUnreadable(t *testing.T) {
	const mediaType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	declared := bombDocx(t, func(z *zip.Writer) {
		// A few bytes stored, 1 GiB declared.
		h := &zip.FileHeader{Name: "word/document.xml", Method: zip.Store, UncompressedSize64: 1 << 30, CompressedSize64: 4}
		w, err := z.CreateRaw(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("<w:d"))
	})
	if _, err := extractor(t).Extract(context.Background(), declared, mediaType); !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("declared bomb: %v", err)
	}

	inflating := bombDocx(t, func(z *zip.Writer) {
		w, err := z.Create("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`))
		para := bytes.Repeat([]byte("<w:p><w:r><w:t>bomb</w:t></w:r></w:p>"), 1<<10)
		for range 360 { // 14 MB, 1.5 million XML nodes, deflated to a few hundred kB
			_, _ = w.Write(para)
		}
		_, _ = w.Write([]byte("</w:body></w:document>"))
	})
	extractor(t) // the module compiled into the cache
	e := docextract.New(docextract.Options{CacheDir: cacheDir, MemoryBytes: 64 << 20})
	defer func() { _ = e.Close(context.Background()) }()
	start := time.Now()
	// The allocation over the cap aborts the module (a trap).
	if _, err := e.Extract(context.Background(), inflating, mediaType); !errors.Is(err, ports.ErrDocumentUnreadable) {
		t.Errorf("inflating bomb: %v", err)
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("the memory cap stopped the module after %v", d)
	}
}

// bombDocx is a Word package whose document part body writes.
func bombDocx(t *testing.T, body func(*zip.Writer)) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	body(z)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
