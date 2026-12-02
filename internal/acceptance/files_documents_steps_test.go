package acceptance_test

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Documents read by files.read (E42-46), on the files world: the files of
// "Documents" go through the real router (indexRouter, the function
// cmd/assistant calls) to fake modules of document analysis. A fake module
// answers the text the scenario put in each document, recognised by its
// bytes, and records which files it was sent.

// fileReader is a fake module of document analysis of the files scenarios.
type fileReader struct {
	id      string
	offsite bool
	// types are the document types the module reads.
	types []ports.DocumentType
	docs  *fileDocuments
}

func (m *fileReader) moduleID() string { return m.id }

func (m *fileReader) remote() bool { return m.offsite }

func (m *fileReader) readsType(documentType ports.DocumentType) bool {
	return slices.Contains(m.types, documentType)
}

func (m *fileReader) extract(_ context.Context, data []byte, _ string) (ports.ExtractedText, error) {
	d := m.docs
	d.mu.Lock()
	defer d.mu.Unlock()
	doc, ok := d.byBytes[string(data)]
	if !ok {
		return ports.ExtractedText{}, ports.ErrDocumentUnreadable
	}
	d.sent[m.id] = append(d.sent[m.id], doc.file)
	return doc.text, nil
}

// fileDocument is a document a scenario put in "Documents".
type fileDocument struct {
	file string
	text ports.ExtractedText
}

// fileDocuments are the modules of document analysis of a files scenario
// and the documents they read.
type fileDocuments struct {
	world   *filesWorld
	modules map[string]*fileReader
	order   []string

	mu      sync.Mutex
	byBytes map[string]fileDocument
	sent    map[string][]string // module id → the files it was sent
}

func newFileDocuments(w *filesWorld) *fileDocuments {
	return &fileDocuments{
		world: w, modules: map[string]*fileReader{},
		byBytes: map[string]fileDocument{}, sent: map[string][]string{},
	}
}

// module declares the module id, which reads these types, and makes it
// the reader of documents of the settings: document analysis has one.
func (d *fileDocuments) module(id string, remote bool, types ...ports.DocumentType) {
	if _, ok := d.modules[id]; !ok {
		d.order = append(d.order, id)
	}
	d.modules[id] = &fileReader{id: id, offsite: remote, types: types, docs: d}
	d.world.settings.Documents.Provider = id
}

// Extract implements ports.TextExtractor: the gate of the document
// analysis settings at the time of the read, over the scenario's modules.
func (d *fileDocuments) Extract(ctx context.Context, data []byte, mediaType string) (ports.ExtractedText, error) {
	modules := make([]indexReaderModule, 0, len(d.order))
	for _, id := range d.order {
		modules = append(modules, d.modules[id])
	}
	router, err := indexRouter(d.world.settings.Documents, modules)
	if err != nil {
		return ports.ExtractedText{}, fmt.Errorf("gate: %w", err)
	}
	return router.Extract(ctx, data, mediaType) //nolint:wrapcheck // the gate's own failure, as files.read gets it
}

// write puts a document of this text in "Documents".
func (d *fileDocuments) write(rel string, data []byte, text ports.ExtractedText) error {
	d.mu.Lock()
	d.byBytes[string(data)] = fileDocument{file: rel, text: text}
	d.mu.Unlock()
	return writeFile(filepath.Join(d.world.docs, rel), string(data))
}

// binaryDocument is a fake document of this file, as fakeDocument makes it,
// with the binary comment a real PDF carries after its signature: a PDF is
// never taken for a text file.
func binaryDocument(file string, pages []string) ([]byte, error) {
	data, err := fakeDocument(file, pages)
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return data, err
	}
	signature, rest, _ := bytes.Cut(data, []byte("\n"))
	out := append(append([]byte{}, signature...), "\n%\xe2\xe3\xcf\xd3\n"...)
	return append(out, rest...), nil
}

var codeParam = regexp.MustCompile(`the (\w+) "([^"]*)"`)

// initFileDocuments holds the steps of the documents read by files.read
// (E42-46); the world is the one of initFiles.
func initFileDocuments(sc *godog.ScenarioContext, world func() *filesWorld) {
	docs := func() *fileDocuments {
		w := world()
		if w.documents == nil {
			w.documents = newFileDocuments(w)
		}
		return w.documents
	}

	step(sc, `^the document analysis sends PDF, Office and image documents to the module "([^"]+)", on this computer$`, func(id string) {
		d := docs()
		d.module(id, false, ports.DocumentPDF, ports.DocumentOffice, ports.DocumentImage)
	})
	step(sc, `^the document analysis sends images only to the module "([^"]+)", on another computer, which the user never consented to$`, func(id string) {
		d := docs()
		d.module(id, true, ports.DocumentImage)
		delete(d.world.settings.Documents.ConsentedAt, id)
	})
	step(sc, `^attachments are limited to (\d+) MiB per file$`, func(mib int64) {
		world().settings.Attachments.MaxFileBytes = mib << 20
	})

	step(sc, `^"Documents" holds the (?:Word document|PowerPoint presentation|OpenDocument text|downloaded PDF|image) "([^"]+)" whose text is "([^"]*)"$`,
		func(rel, text string) error {
			if strings.EqualFold(filepath.Ext(rel), ".png") {
				data, err := encodedPNG(picture(2, 2))
				if err != nil {
					return err
				}
				return docs().write(rel, data, ports.ExtractedText{Text: text})
			}
			data, err := binaryDocument(rel, []string{text})
			if err != nil {
				return err
			}
			extracted := ports.ExtractedText{Text: text}
			if strings.EqualFold(filepath.Ext(rel), ".pdf") {
				extracted = ports.ExtractedText{Pages: []string{text}}
			}
			return docs().write(rel, data, extracted)
		})
	step(sc, `^"Documents" holds the PDF "([^"]+)" with the pages:$`, func(rel string, table *godog.Table) error {
		pages := make([]string, 0, len(table.Rows))
		for _, row := range table.Rows {
			pages = append(pages, row.Cells[0].Value)
		}
		data, err := binaryDocument(rel, pages)
		if err != nil {
			return err
		}
		return docs().write(rel, data, ports.ExtractedText{Pages: pages})
	})
	step(sc, `^"Documents" holds a PDF "([^"]+)" of (\d+) MiB$`, func(rel string, mib int) error {
		head, err := binaryDocument(rel, []string{"A scanned contract."})
		if err != nil {
			return err
		}
		data := slices.Concat(head, []byte("%"+strings.Repeat("x", mib<<20)+"\n"))
		return docs().write(rel, data, ports.ExtractedText{Pages: []string{"A scanned contract."}})
	})
	step(sc, `^"Documents" holds the archive "([^"]+)"$`, func(rel string) error {
		data, err := zipOf(map[string]string{"holiday.txt": "Photos of the summer holiday."})
		if err != nil {
			return err
		}
		return docs().write(rel, data, ports.ExtractedText{Text: "Photos of the summer holiday."})
	})

	step(sc, `^the model receives the pages, each after its marker:$`, func(table *godog.Table) error {
		text, err := world().success()
		if err != nil {
			return err
		}
		rest := text
		for _, row := range table.Rows {
			want := row.Cells[0].Value + "\n" + row.Cells[1].Value
			i := strings.Index(rest, want)
			if i < 0 {
				return fmt.Errorf("no %q, in order, in:\n%s", want, text)
			}
			rest = rest[i+len(want):]
		}
		return nil
	})
	step(sc, `^the module "([^"]+)" was sent "([^"]+)"$`, func(id, rel string) error {
		d := docs()
		d.mu.Lock()
		defer d.mu.Unlock()
		if sent := d.sent[id]; len(sent) != 1 || sent[0] != rel {
			return fmt.Errorf("the module %s was sent %v, want [%s]", id, sent, rel)
		}
		return nil
	})
	step(sc, `^no module of document analysis was sent anything$`, func() error {
		d := docs()
		d.mu.Lock()
		defer d.mu.Unlock()
		for id, sent := range d.sent {
			if len(sent) > 0 {
				return fmt.Errorf("the module %s was sent %v", id, sent)
			}
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" fails with the code "([^"]+)", with (.+)$`, func(name, code, params string) error {
		f, err := world().finishedCall(name)
		if err != nil {
			return err
		}
		if f.Status != command.StatusFailed || f.Error == nil {
			return fmt.Errorf("status %s, coded error %v, result %q", f.Status, f.Error != nil, f.Result)
		}
		if string(f.Error.Code) != code {
			return fmt.Errorf("code %q (%s), want %q", f.Error.Code, f.Error.Error(), code)
		}
		for _, m := range codeParam.FindAllStringSubmatch(params, -1) {
			if got := f.Error.Params[m[1]]; got != m[2] {
				return fmt.Errorf("parameter %s = %q, want %q (%s)", m[1], got, m[2], f.Error.Error())
			}
		}
		return nil
	})
}
