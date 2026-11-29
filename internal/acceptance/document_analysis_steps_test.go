package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis steps (E38-4): the router, through ports.TextExtractor,
// over fake modules (docrouter_seam_test.go builds it), with the table of
// the scenario or the default one (no module for any type, E38-18); on the
// send world, the attachments read through it.

// testDocuments are real documents the scenarios send to the modules
// (docling, Mistral OCR, the vision module, the Kleia toolkit).
var testDocuments = filepath.Join("testdata", "documents")

// fakeDocModule is a module of the scenarios: it reads every type and
// answers "Text read by <id>.", unless the scenario says otherwise.
type fakeDocModule struct {
	id          string
	unsupported bool  // supports no type
	fail        error // what it answers instead of a text

	mu    sync.Mutex
	asked int
}

func (m *fakeDocModule) moduleID() string { return m.id }

func (m *fakeDocModule) supports(string) bool { return !m.unsupported }

func (m *fakeDocModule) extract(_ context.Context, _ []byte, _ string) (ports.ExtractedText, error) {
	m.mu.Lock()
	m.asked++
	m.mu.Unlock()
	if m.fail != nil {
		return ports.ExtractedText{}, m.fail
	}
	return ports.ExtractedText{Text: "Text read by " + m.id + "."}, nil
}

func (m *fakeDocModule) wasAsked() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.asked > 0
}

// moduleFailure is what a fake module answers, by the scenarios' words.
func moduleFailure(what string) (error, bool) {
	switch what {
	case "is not configured":
		return errModuleNotConfigured, true
	case "finds no text":
		return errDocumentNoText, true
	case "finds the document encrypted":
		return ports.ErrDocumentEncrypted, true
	case "finds the document unreadable":
		return ports.ErrDocumentUnreadable, true
	case "finds the document too large":
		return errors.Join(ports.ErrDocumentUnreadable, errors.New("over the size limit of the module")), true
	}
	return nil, false
}

type docWorld struct {
	table    map[string][]string
	modules  map[string]*fakeDocModule
	order    []string
	defaults bool          // the default table, not the one of the scenario
	ocr      *mistralWorld // Mistral OCR, the module "mistral_ocr" (E38-7)
	docling  *doclingWorld // the module "docling" on a fake docling-serve (E38-8)
	toolkit  *toolkitWorld // the module "kleia_toolkit" on a fake toolkit (E38-5)

	text ports.ExtractedText
	err  error
	read bool
}

func (w *docWorld) module(id string) *fakeDocModule {
	m, ok := w.modules[id]
	if !ok {
		m = &fakeDocModule{id: id}
		w.modules[id] = m
		w.order = append(w.order, id)
	}
	return m
}

// router is the router of the scenario, built when a reader first asks.
func (w *docWorld) router() (ports.TextExtractor, error) {
	if w.defaults {
		modules := make([]sceneModule, 0, len(w.order))
		for _, id := range w.order {
			modules = append(modules, w.modules[id])
		}
		return defaultDocumentRouter(modules)
	}
	if w.docling != nil {
		return w.doclingDocumentRouter()
	}
	if w.toolkit != nil {
		return w.toolkitDocumentRouter()
	}
	modules := make([]sceneModule, 0, len(w.order))
	for _, id := range w.order {
		if w.ocr != nil && id == mistralOCRModuleID {
			continue // the real module, not a fake
		}
		modules = append(modules, w.modules[id])
	}
	if w.ocr != nil {
		return mistralOCRRouter(w.table, w.ocr.rig(), modules)
	}
	return newDocumentRouter(w.table, modules)
}

func (w *docWorld) ask(ctx context.Context, data []byte, mediaType string) error {
	r, err := w.router()
	if err != nil && w.ocr != nil {
		// A router over Mistral OCR that cannot be built is the read's
		// outcome, which the Then steps report (E38-7).
		w.err, w.read = fmt.Errorf("building the router: %w", err), true
		return nil
	}
	if err != nil && (w.docling != nil || w.toolkit != nil) {
		w.err, w.read = err, true // the module "docling" or "kleia_toolkit" not built is the read's failure
		return nil
	}
	if err != nil {
		return err
	}
	w.text, w.err = r.Extract(ctx, data, mediaType)
	w.read = true
	return nil
}

// result is the text read, or why there is none.
func (w *docWorld) result() (ports.ExtractedText, error) {
	if !w.read {
		return ports.ExtractedText{}, errors.New("no document was read")
	}
	if w.err != nil {
		return ports.ExtractedText{}, fmt.Errorf("the read failed: %w", w.err)
	}
	return w.text, nil
}

func (w *docWorld) failure() error {
	if !w.read {
		return errors.New("no document was read")
	}
	if w.err == nil {
		return fmt.Errorf("the read gave %+v, want a failure", w.text)
	}
	return nil
}

func init() {
	laterSendSteps = append(laterSendSteps, documentAnalysisSendSteps)
}

func initDocumentAnalysis(sc *godog.ScenarioContext) {
	var w *docWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		w = &docWorld{table: map[string][]string{}, modules: map[string]*fakeDocModule{}}
		return ctx, nil
	})

	doclingSteps(sc, func() *docWorld { return w })
	toolkitDocumentSteps(sc, func() *docWorld { return w })

	step(sc, `^the user's routing table sends (pdf|image|office|ebook|other) documents to "([^"]+)"(?: then "([^"]+)")?$`, func(kind, a, b string) {
		for _, id := range []string{a, b} {
			if id == "" {
				continue
			}
			w.module(id)
			w.table[kind] = append(w.table[kind], id)
		}
	})
	step(sc, `^the module "([^"]+)" (does not support the type|is not configured|finds no text|finds the document (?:encrypted|unreadable|too large))$`, func(id, what string) error {
		m := w.module(id)
		if what == "does not support the type" {
			m.unsupported = true
			return nil
		}
		fail, ok := moduleFailure(what)
		if !ok {
			return fmt.Errorf("no module answer %q", what)
		}
		m.fail = fail
		return nil
	})
	step(sc, `^Kleia uses its default routing table, with the module "([^"]+)" registered$`, func(id string) {
		w.module(id)
		w.defaults = true
	})

	step(sc, `^a reader asks for the text of a document of media type "([^"]+)"$`, func(ctx context.Context, mediaType string) error {
		return w.ask(ctx, []byte("a document of the scenarios"), mediaType)
	})
	step(sc, `^a reader asks for the text of "([^"]+)" from the extractor's test documents$`, func(ctx context.Context, name string) error {
		data, err := os.ReadFile(filepath.Join(testDocuments, name))
		if err != nil {
			return err
		}
		mediaType, _, ok := attachment.Detect(data)
		if !ok {
			return fmt.Errorf("no media type detected for %s", name)
		}
		return w.ask(ctx, data, mediaType)
	})

	step(sc, `^the text is "([^"]+)", produced by the module "([^"]+)"$`, func(text, id string) error {
		got, err := w.result()
		if err != nil {
			return err
		}
		if got.Text != text {
			return fmt.Errorf("the text is %q, want %q", got.Text, text)
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("the text was produced by the module %q, want %q", module, id)
		}
		return nil
	})
	step(sc, `^the text holds "([^"]+)", produced by the module "([^"]+)"$`, func(want, id string) error {
		got, err := w.result()
		if err != nil {
			return err
		}
		if !strings.Contains(got.Text+strings.Join(got.Pages, "\f"), want) {
			return fmt.Errorf("no %q in the text %q, pages %q", want, got.Text, got.Pages)
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("the text was produced by the module %q, want %q", module, id)
		}
		return nil
	})
	step(sc, `^the module "([^"]+)" was not asked$`, func(id string) error {
		m, ok := w.modules[id]
		if !ok {
			return fmt.Errorf("no module %q in the scenario", id)
		}
		if !w.read {
			return errors.New("no document was read")
		}
		if m.wasAsked() {
			return fmt.Errorf("the module %q was asked", id)
		}
		return nil
	})
	step(sc, `^the read fails as (encrypted|unreadable)$`, func(outcome string) error {
		if err := w.failure(); err != nil {
			return err
		}
		want := ports.ErrDocumentUnreadable
		if outcome == "encrypted" {
			want = ports.ErrDocumentEncrypted
		}
		if !errors.Is(w.err, want) {
			return fmt.Errorf("the read failed with %w, want %w", w.err, want)
		}
		return nil
	})
	step(sc, `^the read fails with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		if err := w.failure(); err != nil {
			return err
		}
		return coded(w.err, code, table)
	})

	// One parameter line, "k=v; k=v": shared by the modules' scenarios
	// (Mistral OCR E38-7, docling E38-8).
	step(sc, `^the read fails with the code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		if err := w.failure(); err != nil {
			return err
		}
		c, ok := errcode.As(w.err)
		if !ok {
			return fmt.Errorf("an error without a code, want %s: %w", code, w.err)
		}
		if string(c.Code) != code || fmt.Sprint(c.Params) != fmt.Sprint(parameters(params)) {
			return fmt.Errorf("code %s %v, want %s %v", c.Code, c.Params, code, parameters(params))
		}
		return nil
	})

	initMistralOCR(sc, func() *docWorld { return w })
}

// useDocumentRouter has the attachments of the send world read through r.
func useDocumentRouter(w *sendWorld, r ports.TextExtractor) {
	w.extractor = r
	w.keeper = attachment.NewKeeper(w.db, w.blobs, func() ports.AttachmentLimits { return w.limits },
		attachment.WithOnDelete(w.copies.Forget), attachment.WithTextExtractor(w.extractor))
	w.manager = nil
}

// documentAnalysisSendSteps are the steps of the attachments read through
// the router, on the send world.
func documentAnalysisSendSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	useRouter := useDocumentRouter
	step(sc, `^Kleia reads attached documents through a routing table with no module for (office|pdf) documents$`, func(kind string) error {
		other := map[string]string{"office": "pdf", "pdf": "office"}[kind]
		r, err := newDocumentRouter(map[string][]string{other: {"reader"}}, []sceneModule{&fakeDocModule{id: "reader"}})
		if err != nil {
			return err
		}
		useRouter(world(), r)
		return nil
	})
	step(sc, `^Kleia reads attached documents through a routing table whose module for pdf documents finds no text$`, func() error {
		r, err := newDocumentRouter(map[string][]string{"pdf": {"reader"}}, []sceneModule{&fakeDocModule{id: "reader", fail: errDocumentNoText}})
		if err != nil {
			return err
		}
		useRouter(world(), r)
		return nil
	})
	// E38-9: the chip of a PDF no module reads warns that its text could
	// not be read (AttachmentInfo.NoText), as for a scan.
	step(sc, `^the interface receives "([^"]+)" as a PDF without selectable text$`, func(name string) error {
		w := world()
		if w.regErr != nil {
			return fmt.Errorf("the registration failed: %w", w.regErr)
		}
		for _, info := range w.infos {
			if info.Name != name {
				continue
			}
			if info.Kind != "pdf" || !info.NoText {
				return fmt.Errorf("the interface received %+v, want a PDF flagged without selectable text", info)
			}
			return nil
		}
		return fmt.Errorf("the interface received no %q: %+v", name, w.infos)
	})
	// E38-18: the router of settings holding no table, a module registered.
	step(sc, `^Kleia reads attached documents through its default routing table$`, func() error {
		r, err := defaultDocumentRouter([]sceneModule{&fakeDocModule{id: "kleia_toolkit"}})
		if err != nil {
			return err
		}
		useRouter(world(), r)
		return nil
	})
}
