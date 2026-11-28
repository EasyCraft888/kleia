package acceptance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cucumber/godog"
	"github.com/google/uuid"

	"github.com/easycraft/kleia/internal/ports"
)

// The index scenario of the toolkit stack (E45-7, @network): a round on
// the store kind kleia_toolkit as Kleia opens it (toolkitgrpc.Client.
// StoreIndex), under an installation id of the scenario's own, so that it
// never touches a computer's index. It forgets what it wrote, in the
// scenario and again after it, whatever the outcome; the empty collection
// it leaves is the operator's to delete (ADR 0084 § Index, orphans).

// stackModel is the model the scenario's collection is labelled with.
var stackModel = ports.EmbeddingModel{ID: ports.KleiaToolkit + "/" + ports.ToolkitEmbeddingModel, Dimensions: 768}

func initToolkitStackIndex(sc *godog.ScenarioContext) {
	step(sc, `^the Kleia toolkit store, under an installation id of the scenario's own$`, func() {
		// The Background's client named another id: one id per client.
		_ = stackW.client.Close()
		stackW.open(uuid.NewString())
		s := ports.Settings{Toolkit: stackW.settings}
		s.Knowledge.Store.Provider = ports.KleiaToolkit
		// The user's consent, as the settings record it for a toolkit on
		// another computer; none is needed on this one.
		s.Knowledge.Store.ConsentedAt = time.Now()
		stackW.index = stackW.client.StoreIndex(s, func() ports.ToolkitSettings { return stackW.settings })
	})
	step(sc, `^Kleia indexes a note saying "([^"]*)" with the toolkit's embeddings$`, stackIndexNote)
	step(sc, `^Kleia searches the toolkit store for "([^"]*)"$`, stackSearch)
	step(sc, `^the note is the first hit$`, func() error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		if len(stackW.hits) == 0 || stackW.hits[0].KnowledgeRef != stackW.note {
			return fmt.Errorf("the search found %v, want %v first", stackW.hits, stackW.note)
		}
		return nil
	})
	step(sc, `^Kleia forgets the note$`, func() {
		ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
		defer cancel()
		stackW.err = stackW.index.Forget(ctx, stackW.note)
	})
	step(sc, `^the toolkit store no longer lists it$`, func() error {
		if err := toolkitCalled(); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
		defer cancel()
		sources, err := stackW.index.Sources(ctx)
		if err != nil {
			return fmt.Errorf("the toolkit store's sources: %w", err)
		}
		for _, s := range sources {
			if s.KnowledgeRef == stackW.note {
				return fmt.Errorf("the toolkit store still lists %v", stackW.note)
			}
		}
		stackW.note = ports.KnowledgeRef{}
		return nil
	})
}

// stackIndexNote embeds text with the toolkit's embedder and writes it to
// the toolkit store as one note, under a path no other run uses.
func stackIndexNote(text string) {
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	vectors, err := stackW.client.Embedder(stackW.settings, ports.ToolkitEmbeddingModel, stackModel.Dimensions).
		Embed(ctx, ports.EmbedDocument, []string{text})
	if err != nil {
		stackW.err = err
		return
	}
	if _, err := stackW.index.SetModel(ctx, stackModel); err != nil {
		stackW.err = err
		return
	}
	stackW.note = ports.KnowledgeRef{Kind: ports.KnowledgeNote, Ref: "/kleia-stack-test/" + uuid.NewString() + ".md"}
	stackW.err = stackW.index.Upsert(ctx,
		ports.KnowledgeSource{KnowledgeRef: stackW.note, Fingerprint: uuid.NewString()},
		[]ports.KnowledgeChunk{{Text: text, Vector: vectors[0]}})
}

// stackSearch searches the toolkit store with the query's vector and text.
func stackSearch(query string) {
	if stackW.err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	vectors, err := stackW.client.Embedder(stackW.settings, ports.ToolkitEmbeddingModel, stackModel.Dimensions).
		Embed(ctx, ports.EmbedQuery, []string{query})
	if err != nil {
		stackW.err = err
		return
	}
	stackW.hits, stackW.err = stackW.index.Search(ctx, ports.KnowledgeQuery{Text: query, Vector: vectors[0], Limit: 5})
}

// forgetNote forgets the note a scenario indexed and left behind (a failed
// step), on a fresh context.
func (w *toolkitStackWorld) forgetNote() {
	if w.index == nil || w.note == (ports.KnowledgeRef{}) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolkitTimeout)
	defer cancel()
	_ = w.index.Forget(ctx, w.note)
}

// stackBook is a minimal valid EPUB 3 of one chapter, as pandoc reads it:
// the mimetype first and stored, a package with its manifest, spine and
// navigation document.
func stackBook(title, text string) ([]byte, error) {
	files := []struct{ name, body string }{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`},
		{"OEBPS/content.opf", `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="id">urn:uuid:` + uuid.NewString() + `</dc:identifier>
<dc:title>Kleia toolkit smoke test</dc:title><dc:language>en</dc:language>
<meta property="dcterms:modified">2026-01-01T00:00:00Z</meta>
</metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="ch1" href="chapter-01.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine><itemref idref="ch1"/></spine>
</package>`},
		{"OEBPS/nav.xhtml", `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>Contents</title></head>
<body><nav epub:type="toc"><ol><li><a href="chapter-01.xhtml">` + title + `</a></li></ol></nav></body></html>`},
		{"OEBPS/chapter-01.xhtml", `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + title + `</title></head>
<body><h1>` + title + `</h1><p>` + text + `</p></body></html>`},
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		method := zip.Deflate
		if f.name == "mimetype" {
			method = zip.Store
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: method})
		if err != nil {
			return nil, fmt.Errorf("epub %s: %w", f.name, err)
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			return nil, fmt.Errorf("epub %s: %w", f.name, err)
		}
	}
	if err := z.Close(); err != nil {
		return nil, errors.Join(errors.New("epub"), err)
	}
	return b.Bytes(), nil
}
