package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/docextract"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// Office steps (E17-11), on the world of the send steps. The documents of
// the extraction scenarios are the real ones of the extractor's tests,
// read by the real extractor (anydoc under wazero); the others are small
// packages whose "kleia.md" entry holds the text the fake extractor
// answers.

// officeText is the entry of a fake office document holding its text;
// officeEncrypted and officeDamaged mark a document the fake extractor
// reports protected by a password, or unreadable.
const (
	officeText      = "kleia.md"
	officeEncrypted = "kleia-encrypted"
	officeDamaged   = "kleia-damaged"
)

// testDocuments are the documents of the extractor's tests.
var testDocuments = filepath.Join("..", "adapters", "docextract", "testdata")

// The embedded extractor, compiled once for the whole run.
var (
	realExtractor     *docextract.Extractor
	realExtractorOnce sync.Once
	realExtractorErr  error
)

func embeddedExtractor(ctx context.Context) (*docextract.Extractor, error) {
	realExtractorOnce.Do(func() {
		realExtractor = docextract.New(docextract.Options{})
		realExtractorErr = realExtractor.Warm(ctx)
	})
	return realExtractor, realExtractorErr
}

// closeEmbeddedExtractor frees the embedded extractor, if a scenario
// compiled it.
func closeEmbeddedExtractor() {
	if realExtractor != nil {
		_ = realExtractor.Close(context.Background())
	}
}

// fakeOffice reads the fake office documents of the scenarios; ok is false
// for a content that is not a zip archive.
func fakeOffice(data []byte) (ports.ExtractedText, bool, error) {
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return ports.ExtractedText{}, false, nil
	}
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ports.ExtractedText{}, true, errors.Join(ports.ErrDocumentUnreadable, err)
	}
	for _, f := range r.File {
		switch f.Name {
		case officeEncrypted:
			return ports.ExtractedText{}, true, ports.ErrDocumentEncrypted
		case officeDamaged:
			return ports.ExtractedText{}, true, ports.ErrDocumentUnreadable
		case officeText:
			rc, err := f.Open()
			if err != nil {
				return ports.ExtractedText{}, true, err
			}
			text, err := io.ReadAll(rc)
			_ = rc.Close()
			return ports.ExtractedText{Text: string(text)}, true, err
		}
	}
	// A package of the detection scenarios: no text.
	return ports.ExtractedText{}, true, nil
}

var (
	sheetRows    = regexp.MustCompile(`^Excel workbook of (\d+) rows in its sheet (\S+)$`)
	documentRows = regexp.MustCompile(`^Word document of (\d+) lines$`)
)

// officeContent is the bytes of a described office document: a fake one
// for the fake extractor, a legacy or encrypted Compound File, a
// macro-enabled package.
func officeContent(desc string) ([]byte, bool, error) {
	if m := sheetRows.FindStringSubmatch(desc); m != nil {
		n, _ := strconv.Atoi(m[1])
		var b strings.Builder
		fmt.Fprintf(&b, "## %s\n\n| Item | Qty |\n| --- | --- |\n", m[2])
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "| Item %d | %d |\n", i, i)
		}
		data, err := fakeOOXML("spreadsheetml.sheet.main", officeText, b.String())
		return data, true, err
	}
	if m := documentRows.FindStringSubmatch(desc); m != nil {
		n, _ := strconv.Atoi(m[1])
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "Paragraph %d of the minutes.\n", i)
		}
		data, err := fakeOOXML("wordprocessingml.document.main", officeText, b.String())
		return data, true, err
	}
	var data []byte
	var err error
	switch desc {
	case "damaged Word document":
		data, err = fakeOOXML("wordprocessingml.document.main", officeDamaged, "")
	case "OpenDocument text protected by a password":
		data, err = zipOf(map[string]string{"mimetype": "application/vnd.oasis.opendocument.text", officeEncrypted: ""})
	case "Word document protected by a password":
		data = compoundFile("EncryptionInfo", "EncryptedPackage")
	case "legacy Word document":
		data = compoundFile("WordDocument", "1Table")
	case "legacy Excel workbook":
		data = compoundFile("Workbook")
	case "legacy PowerPoint presentation":
		data = compoundFile("PowerPoint Document", "Current User")
	case "macro-enabled Word document":
		data, err = macroEnabled("ms-word.document.macroEnabled.main")
	case "macro-enabled Excel workbook":
		data, err = macroEnabled("ms-excel.sheet.macroEnabled.main")
	case "macro-enabled PowerPoint presentation":
		data, err = macroEnabled("ms-powerpoint.presentation.macroEnabled.main")
	case "macro-enabled OpenDocument text":
		data, err = zipOf(map[string]string{"mimetype": "application/vnd.oasis.opendocument.text", "content.xml": "<o/>", "Basic/Standard/Module1.xml": "Sub Main"})
	case "macro-enabled OpenDocument spreadsheet":
		data, err = zipOf(map[string]string{"mimetype": "application/vnd.oasis.opendocument.spreadsheet", "content.xml": "<o/>", "Scripts/python/macro.py": "print()"})
	default:
		return nil, false, nil
	}
	return data, true, err
}

// fakeOOXML is an OOXML package of this main part type, with one more
// entry for the fake extractor.
func fakeOOXML(main, entry, content string) ([]byte, error) {
	return zipOf(map[string]string{"[Content_Types].xml": ooxmlTypes(main), entry: content})
}

// macroEnabled is a package whose main part is macro-enabled, with the
// project of its macros.
func macroEnabled(main string) ([]byte, error) {
	types := `<?xml version="1.0"?><Types><Override PartName="/main.xml" ContentType="application/vnd.` + main + `+xml"/></Types>`
	return zipOf(map[string]string{"[Content_Types].xml": types, "vbaProject.bin": "Sub AutoOpen()"})
}

// compoundFile is the start of a Compound File (OLE2) container whose
// directory names these streams, in UTF-16LE.
func compoundFile(streams ...string) []byte {
	b := []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	b = append(b, make([]byte, 504)...)
	for _, s := range append([]string{"Root Entry"}, streams...) {
		entry := make([]byte, 128)
		for i := range len(s) {
			entry[2*i] = s[i]
		}
		b = append(b, entry...)
	}
	return b
}

// documentText is the text of a file the model reads, between its
// delimiters, in the last request.
func (w *sendWorld) documentText(name string) (string, error) {
	if w.sendErr != nil {
		return "", w.sendErr
	}
	parts, err := w.lastUserParts()
	if err != nil {
		return "", err
	}
	open := "<file name=\"" + name + "\">\n"
	for _, p := range parts {
		t, ok := p.(ports.TextPart)
		if !ok {
			continue
		}
		text := strings.TrimSpace(t.Text)
		if body, ok := strings.CutPrefix(text, open); ok {
			if body, ok = strings.CutSuffix(body, "</file>"); ok {
				return body, nil
			}
		}
	}
	return "", fmt.Errorf("no text of %s in %+v", name, parts)
}

// officeFullText is the text of a fake office document, for the
// truncation of a text over the budget.
func officeFullText(data []byte) (string, error) {
	text, ok, err := fakeOffice(data)
	if err != nil || !ok || text.Text == "" {
		return "", errors.Join(errors.New("not an office document of the scenarios"), err)
	}
	return text.Text, nil
}

func officeSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^Kleia extracts documents with its embedded extractor$`, func(ctx context.Context) error {
		x, err := embeddedExtractor(ctx)
		if err != nil {
			return err
		}
		w := world()
		w.extractor = x
		w.keeper = attachment.NewKeeper(w.db, w.blobs, func() ports.AttachmentLimits { return w.limits },
			attachment.WithOnDelete(w.copies.Forget), attachment.WithTextExtractor(w.extractor))
		w.manager = nil
		return nil
	})
	step(sc, `^the user registered "([^"]+)" from the extractor's test documents(?: and "([^"]+)" from the extractor's test documents)?$`, func(ctx context.Context, a, b string) error {
		w := world()
		var names []string
		for _, name := range []string{a, b} {
			if name == "" {
				continue
			}
			data, err := os.ReadFile(filepath.Join(testDocuments, name))
			if err != nil {
				return err
			}
			w.contents[name] = data
			if err := os.WriteFile(filepath.Join(w.disk, name), data, 0o600); err != nil {
				return err
			}
			names = append(names, name)
		}
		if err := w.registerPaths(ctx, names...); err != nil {
			return err
		}
		return w.regErr
	})
	step(sc, `^the model reads "([^"]+)", then the text of "([^"]+)" between its delimiters, starting with "([^"]+)"$`, func(text, name, start string) error {
		w := world()
		parts, err := w.lastUserParts()
		if err != nil {
			return err
		}
		if len(parts) != 2 {
			return fmt.Errorf("the model reads %+v", parts)
		}
		if t, ok := parts[0].(ports.TextPart); !ok || t.Text != text {
			return fmt.Errorf("the model reads %+v", parts)
		}
		body, err := w.documentText(name)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(body, start) {
			return fmt.Errorf("the text of %s starts with %q", name, body[:min(len(body), 80)])
		}
		return nil
	})
	step(sc, `^the text of "([^"]+)" the model reads holds, in order:$`, func(name string, lines *godog.DocString) error {
		body, err := world().documentText(name)
		if err != nil {
			return err
		}
		rest := body
		for _, line := range strings.Split(lines.Content, "\n") {
			i := strings.Index(rest, line)
			if i < 0 {
				return fmt.Errorf("no %q in order in the text of %s:\n%s", line, name, body)
			}
			rest = rest[i+len(line):]
		}
		return nil
	})
	step(sc, `^the text of "([^"]+)" the model reads does not hold "([^"]+)"$`, func(name, absent string) error {
		body, err := world().documentText(name)
		if err != nil {
			return err
		}
		if strings.Contains(body, absent) {
			return fmt.Errorf("%q in the text of %s:\n%s", absent, name, body)
		}
		return nil
	})
	step(sc, `^the attachment settings allow (\d+) rows per sheet$`, func(rows int) {
		world().limits.MaxSheetRows = rows
	})
	step(sc, `^the interface receives "([^"]+)" with the sheet "([^"]+)" cut to (\d+) of (\d+) rows$`, func(name, sheet string, shown, total int) error {
		w := world()
		if w.regErr != nil {
			return w.regErr
		}
		want := []wails.SheetCutInfo{{Sheet: sheet, Shown: shown, Total: total}}
		if len(w.infos) != 1 || w.infos[0].Name != name || w.infos[0].Kind != "office" || !reflect.DeepEqual(w.infos[0].Sheets, want) {
			return fmt.Errorf("received %+v, want the sheets %+v", w.infos, want)
		}
		return nil
	})
	step(sc, `^the interface receives "([^"]+)" with no sheet cut$`, func(name string) error {
		w := world()
		if w.regErr != nil {
			return w.regErr
		}
		if len(w.infos) != 1 || w.infos[0].Name != name || w.infos[0].Sheets != nil {
			return fmt.Errorf("received %+v", w.infos)
		}
		return nil
	})
	step(sc, `^the card of "([^"]+)" tells the sheet "([^"]+)" was cut to (\d+) of (\d+) rows$`, func(name, sheet string, shown, total int) error {
		want := []wails.SheetCutInfo{{Sheet: sheet, Shown: shown, Total: total}}
		for _, m := range world().opened.Messages {
			for _, a := range m.Attachments {
				if a.Name == name && reflect.DeepEqual(a.Sheets, want) {
					return nil
				}
			}
		}
		return fmt.Errorf("opened %+v, want %s with the sheets %+v", world().opened.Messages, name, want)
	})
}
