package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Document analysis steps (E38-4, E47-10): the gate of document analysis,
// through ports.TextExtractor, over the one fake module of the scenario
// (docrouter_seam_test.go builds it), which the user chose or not, and
// consented to or not; on the send world, the attachments read through it.

// testDocuments are real documents the scenarios send to the modules
// (the Kleia toolkit).
var testDocuments = filepath.Join("testdata", "documents")

// fakeDocModule is a module of the scenarios: it reads every type and
// answers "Text read by <id>.", unless the scenario says otherwise.
type fakeDocModule struct {
	id          string
	remote      bool     // sends the documents off this computer
	unsupported bool     // supports no type
	except      string   // the one type it does not read; "": none
	types       []string // the only types it reads; nil: every type
	fail        error    // what it answers instead of a text

	mu    sync.Mutex
	asked int
}

func (m *fakeDocModule) moduleID() string { return m.id }

func (m *fakeDocModule) isRemote() bool { return m.remote }

func (m *fakeDocModule) supports(documentType string) bool {
	return !m.unsupported && documentType != m.except && (m.types == nil || slices.Contains(m.types, documentType))
}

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
	reader    *fakeDocModule // the module of the scenario; nil: none yet
	chosen    bool           // the user chose it to read documents
	consented bool           // the user consented to send documents to it
	toolkit   *toolkitWorld  // the module "kleia_toolkit" on a fake toolkit (E38-5)

	text ports.ExtractedText
	err  error
	read bool
}

// module is the module of the scenario, named id.
func (w *docWorld) module(id string) (*fakeDocModule, error) {
	if w.reader == nil {
		w.reader = &fakeDocModule{id: id}
	}
	if w.reader.id != id {
		return nil, fmt.Errorf("the scenario's module is %q, not %q: document analysis has one module", w.reader.id, id)
	}
	return w.reader, nil
}

// router is the gate of the scenario, built when a reader first asks.
func (w *docWorld) router() (ports.TextExtractor, error) {
	if w.toolkit != nil {
		return w.toolkitDocumentRouter()
	}
	if w.reader == nil {
		return nil, errors.New("no module of document analysis in the scenario")
	}
	return documentGate(readerSettings(w.reader.id, w.chosen, w.consented), w.reader)
}

func (w *docWorld) ask(ctx context.Context, data []byte, mediaType string) error {
	r, err := w.router()
	if err != nil && w.toolkit != nil {
		w.err, w.read = err, true // the module "kleia_toolkit" not built is the read's failure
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
		w = &docWorld{}
		return ctx, nil
	})

	toolkitDocumentSteps(sc, func() *docWorld { return w })

	step(sc, `^the user chose the module "([^"]+)" to read documents$`, func(id string) error {
		if _, err := w.module(id); err != nil {
			return err
		}
		w.chosen = true
		return nil
	})
	step(sc, `^the user chose no module to read documents, the module "([^"]+)" being registered$`, func(id string) error {
		_, err := w.module(id)
		return err
	})
	step(sc, `^the module "([^"]+)" sends the documents to another computer, and the user (consented|never consented) to it$`, func(id, consent string) error {
		m, err := w.module(id)
		if err != nil {
			return err
		}
		m.remote = true
		w.consented = consent == "consented"
		return nil
	})
	step(sc, `^the module "([^"]+)" (does not support the type|is not configured|finds no text|finds the document (?:encrypted|unreadable|too large))$`, func(id, what string) error {
		m, err := w.module(id)
		if err != nil {
			return err
		}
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
	step(sc, `^the read finds no text, by the module "([^"]+)"$`, func(id string) error {
		got, err := w.result()
		if err != nil {
			return err
		}
		if got.Text != "" || len(got.Pages) != 0 {
			return fmt.Errorf("the read gave %+v, want no text", got)
		}
		if module := producedBy(got); module != id {
			return fmt.Errorf("the answer came from the module %q, want %q", module, id)
		}
		return nil
	})
	step(sc, `^the module "([^"]+)" was not asked$`, func(id string) error {
		if w.reader == nil || w.reader.id != id {
			return fmt.Errorf("no module %q in the scenario", id)
		}
		if !w.read {
			return errors.New("no document was read")
		}
		if w.reader.wasAsked() {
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

	// One parameter line, "k=v; k=v".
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
}

// useDocumentRouter has the attachments of the send world read through r.
func useDocumentRouter(w *sendWorld, r ports.TextExtractor) {
	w.extractor = r
	w.keeper = attachment.NewKeeper(w.db, w.blobs, func() ports.AttachmentLimits { return w.limits },
		attachment.WithOnDelete(w.copies.Forget), attachment.WithTextExtractor(w.extractor))
	w.manager = nil
}

// documentAnalysisSendSteps are the steps of the attachments read through
// the gate, on the send world.
func documentAnalysisSendSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	// use has the attachments read through the gate over reader, which
	// the user chose or not.
	use := func(reader *fakeDocModule, chosen bool) error {
		r, err := documentGate(readerSettings(reader.id, chosen, false), reader)
		if err != nil {
			return err
		}
		useDocumentRouter(world(), r)
		return nil
	}
	step(sc, `^Kleia reads attached documents through a module that does not read (office|pdf) documents$`, func(kind string) error {
		return use(&fakeDocModule{id: "reader", except: kind}, true)
	})
	step(sc, `^Kleia reads attached documents through a module that finds no text in pdf documents$`, func() error {
		return use(&fakeDocModule{id: "reader", fail: errDocumentNoText}, true)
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
	// E38-18, E47-10: the module registered, the user's choice never made.
	step(sc, `^Kleia reads attached documents through a module the user did not choose$`, func() error {
		return use(&fakeDocModule{id: "kleia_toolkit"}, false)
	})
}
