package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/docling"
	"github.com/easycraft/kleia/internal/adapters/docrouter"
	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

// Kleia toolkit settings steps (E38-21, ADR 0065): the Wails services of
// the "Kleia toolkit", "Transcription", "Semantic search" and "Documents"
// sections on one real configuration file, and the transcriber, embedder
// and document router Kleia builds from it. The fake toolkit is the real
// gateway on an in-memory listener (fakeGateway), reached by the desktop's
// gateway client: its health is grpc.health.v1 (E45-1, ADR 0084).

type toolkitSettingsWorld struct {
	dir   string
	store *yamlconfig.Store
	now   time.Time

	toolkit       *wails.ToolkitService
	transcription *wails.TranscriptionService
	knowledge     *wails.KnowledgeService
	documents     *wails.DocumentsService

	fake   *fakeGateway
	client *toolkitgrpc.Client
	// The toolkit's key (E45-2): the keychain, a second gateway, the
	// addresses the client dialled, the last embedding's failure.
	secrets  *mutableSecrets
	second   *fakeGateway
	dialled  dialLog
	embedded error

	view       wails.ToolkitView
	health     wails.ToolkitHealthView
	offers     map[string]bool // section → the toolkit offered as remote
	err        error
	transcribe error
	embed      error
	read       error
	readSent   *refusingTransport
}

var tsx *toolkitSettingsWorld

// refusingTransport counts the requests and answers none: what a module
// gated by its consent must never send.
type refusingTransport struct {
	mu sync.Mutex
	n  int
}

func (c *refusingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return nil, errors.New("nothing may be sent without a consent")
}

func (c *refusingTransport) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// toolkitCapabilities maps the capability of a step to its log name.
var toolkitCapabilities = map[string]ports.Capability{
	"transcription":     ports.CapabilityTranscription,
	"document analysis": ports.CapabilityDocumentAnalysis,
	"embedding":         ports.CapabilityEmbedding,
}

func initToolkitSettings(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tsx = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tsx != nil {
			if tsx.fake != nil {
				tsx.fake.Close()
			}
			_ = tsx.client.Close()
			_ = os.RemoveAll(tsx.dir)
		}
		return ctx, nil
	})
	world := func() (*toolkitSettingsWorld, error) {
		if tsx == nil {
			return nil, errors.New("no toolkit settings: the Background declares them")
		}
		return tsx, nil
	}
	edit := func(change func(*ports.Settings)) error {
		w, err := world()
		if err != nil {
			return err
		}
		s := w.store.Current()
		change(&s)
		return w.store.Save(s)
	}

	step(sc, `^the toolkit settings over a configuration file, the clock reading "([^"]+)"$`, newToolkitSettingsWorld)
	step(sc, `^the user opens the toolkit section$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.view = w.toolkit.View()
		return nil
	})
	step(sc, `^the toolkit section shows no address, the default "([^"]+)", not trusted, staying on this computer$`, func(def string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if v := w.view; v.URL != "" || v.DefaultURL != def || v.Trusted || v.Remote {
			return fmt.Errorf("the section shows %+v", v)
		}
		return nil
	})
	step(sc, `^the toolkit section names no capability using the toolkit$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.view.Capabilities) != 0 {
			return fmt.Errorf("capabilities %v", w.view.Capabilities)
		}
		return nil
	})
	step(sc, `^the toolkit section names (transcription|document analysis|embedding) as using the toolkit$`, func(capability string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.toolkit.View().Capabilities; !slices.Equal(got, []string{string(toolkitCapabilities[capability])}) {
			return fmt.Errorf("capabilities %v, want %s", got, toolkitCapabilities[capability])
		}
		return nil
	})
	step(sc, `^the user saves the toolkit address "([^"]*)", (trusted|not trusted), (without consenting|consenting)$`, func(url, trust, consent string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.err = w.toolkit.Set(wails.ToolkitChoiceView{URL: url, Trusted: trust == "trusted", Consent: consent == "consenting"})
		return nil
	})
	step(sc, `^the toolkit save is refused with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if c, ok := errcode.As(w.err); !ok || string(c.Code) != code {
			return fmt.Errorf("the save answered %s, want %s", described(w.err), code)
		}
		return nil
	})
	step(sc, `^the configuration file holds the toolkit address "([^"]+)", (trusted|not trusted)$`, func(ctx context.Context, url, trust string) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		if s.Toolkit.URL != url || s.Toolkit.Trusted != (trust == "trusted") {
			return fmt.Errorf("the file holds %+v (save: %s)", s.Toolkit, described(tsx.err))
		}
		return nil
	})
	step(sc, `^the configuration file holds no toolkit address$`, func(ctx context.Context) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		if s.Toolkit != (ports.ToolkitSettings{}) {
			return fmt.Errorf("the file holds %+v", s.Toolkit)
		}
		return nil
	})
	step(sc, `^the application log records (\d+) toolkit endpoint changes?, naming no address$`, func(n int) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var lines []map[string]any
		for _, r := range records {
			if r["msg"] == "toolkit endpoint changed" {
				lines = append(lines, r)
			}
		}
		if len(lines) != n {
			return fmt.Errorf("%d toolkit lines, want %d: %v", len(lines), n, records)
		}
		for _, r := range lines {
			if r["kind"] != ports.KleiaToolkit || strings.Contains(fmt.Sprint(r), "http") {
				return fmt.Errorf("logged %v", r)
			}
		}
		return nil
	})

	step(sc, `^a fake Kleia gateway answering grpc\.health\.v1 is the toolkit address$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.fake, err = startGateway(nil); err != nil {
			return err
		}
		return edit(func(s *ports.Settings) { s.Toolkit = ports.ToolkitSettings{URL: w.fake.url} })
	})
	step(sc, `^the fake gateway of the section is stopped$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.fake.stop()
		return nil
	})
	step(sc, `^the fake gateway received no call$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if calls := w.fake.received(); len(calls) != 0 {
			return fmt.Errorf("the gateway received %d calls", len(calls))
		}
		return nil
	})
	step(sc, `^the section asks whether the toolkit answers$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.health = w.toolkit.Health(ctx)
		return nil
	})
	step(sc, `^the toolkit (answers|does not answer) grpc\.health\.v1$`, func(answers string) error {
		w, err := world()
		if err != nil {
			return err
		}
		// A gateway requiring no key answers ready (E45-2).
		if (w.health.State == wails.ToolkitReady) != (answers == "answers") {
			return fmt.Errorf("health %+v", w.health)
		}
		return nil
	})

	step(sc, `^the toolkit address "([^"]+)", (trusted|not trusted), is saved in the file$`, func(url, trust string) error {
		return edit(func(s *ports.Settings) { s.Toolkit = ports.ToolkitSettings{URL: url, Trusted: trust == "trusted"} })
	})
	step(sc, `^the user opens the transcription, semantic search and documents sections$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.offers = map[string]bool{}
		t, err := w.transcription.View(ctx)
		if err != nil {
			return err
		}
		if t.Toolkit == nil || t.Toolkit.ID != ports.KleiaToolkit {
			return fmt.Errorf("transcription offers %+v", t.Toolkit)
		}
		w.offers["transcription"] = t.Toolkit.Remote
		k, err := w.knowledge.Get(ctx)
		if err != nil {
			return err
		}
		if k.Toolkit == nil || k.Toolkit.ID != ports.KleiaToolkit {
			return fmt.Errorf("semantic search offers %+v", k.Toolkit)
		}
		w.offers["semantic search"] = k.Toolkit.Remote
		d := w.documents.View()
		i := slices.IndexFunc(d.Modules, func(m wails.DocumentModuleView) bool { return m.ID == ports.KleiaToolkit })
		if i < 0 {
			return fmt.Errorf("documents offer %+v", d.Modules)
		}
		w.offers["documents"] = d.Modules[i].Remote
		return nil
	})
	step(sc, `^each section offers the Kleia toolkit, (staying on|leaving) this computer$`, func(where string) error {
		w, err := world()
		if err != nil {
			return err
		}
		for section, remote := range w.offers {
			if remote != (where == "leaving") {
				return fmt.Errorf("%s offers the toolkit remote=%v", section, remote)
			}
		}
		return nil
	})
	step(sc, `^the user chooses the Kleia toolkit for (transcription|document analysis|embedding) in its section$`, func(capability string) error {
		w, err := world()
		if err != nil {
			return err
		}
		switch capability {
		case "transcription":
			return w.transcription.SetProvider(wails.TranscriptionChoiceView{Provider: ports.KleiaToolkit})
		case "embedding":
			return w.knowledge.SetEmbedder(wails.KnowledgeEmbedderView{Provider: ports.KleiaToolkit, Dimensions: 8})
		}
		routes := map[string][]string{}
		for _, t := range ports.DocumentTypes() {
			routes[string(t)] = []string{ports.KleiaToolkit}
		}
		return w.documents.SetRoutes(routes)
	})
	step(sc, `^the configuration file names "([^"]+)" for (transcription|document analysis|embedding), with no model$`, func(ctx context.Context, id, capability string) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		var got ports.CapabilityChoice
		switch capability {
		case "transcription":
			got = s.Transcription.CapabilityChoice
		case "embedding":
			got = s.Knowledge.Embedder.CapabilityChoice
		default:
			for _, t := range ports.DocumentTypes() {
				if ids := s.Documents.Table()[t]; !slices.Equal(ids, []string{id}) {
					return fmt.Errorf("the type %s reads with %v", t, ids)
				}
			}
			return nil
		}
		if got != (ports.CapabilityChoice{Provider: id}) {
			return fmt.Errorf("%s chooses %+v", capability, got)
		}
		return nil
	})
	step(sc, `^the application log records the "([^"]+)" choice changed to "([^"]+)"$`, func(capability, id string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var lines []map[string]any
		for _, r := range records {
			if r["msg"] == "provider choice changed" {
				lines = append(lines, r)
			}
		}
		if len(lines) != 1 || lines[0]["capability"] != capability || !strings.Contains(fmt.Sprint(lines[0]["to"]), id) {
			return fmt.Errorf("logged %v, want one %s change to %s", lines, capability, id)
		}
		return nil
	})

	step(sc, `^transcription, document analysis and embedding use the toolkit on this computer$`, func() error {
		return edit(func(s *ports.Settings) { toolkitUsedBy(s, ports.ToolkitSettings{}, time.Time{}) })
	})
	step(sc, `^transcription, document analysis and embedding use the toolkit at "([^"]+)", with their consents$`, func(url string) error {
		return edit(func(s *ports.Settings) {
			toolkitUsedBy(s, ports.ToolkitSettings{URL: url}, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		})
	})
	step(sc, `^the configuration file records the toolkit consents of transcription, document analysis and embedding on "([^"]+)"$`, func(ctx context.Context, at string) error {
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		if !s.Transcription.ConsentedAt.Equal(want) || !s.Knowledge.Embedder.ConsentedAt.Equal(want) ||
			!s.Documents.ConsentedAt[ports.KleiaToolkit].Equal(want) {
			return fmt.Errorf("consents: transcription %s, embedder %s, documents %v",
				s.Transcription.ConsentedAt, s.Knowledge.Embedder.ConsentedAt, s.Documents.ConsentedAt)
		}
		return nil
	})
	step(sc, `^the transcription consent is for the address "([^"]+)"$`, func(ctx context.Context, url string) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		if s.Transcription.ConsentedTo != url {
			return fmt.Errorf("consented to %q", s.Transcription.ConsentedTo)
		}
		return nil
	})
	step(sc, `^the configuration file records no toolkit consent$`, func(ctx context.Context) error {
		s, err := toolkitReload(ctx)
		if err != nil {
			return err
		}
		_, documents := s.Documents.ConsentedAt[ports.KleiaToolkit]
		if !s.Transcription.ConsentedAt.IsZero() || s.Transcription.ConsentedTo != "" || !s.Knowledge.Embedder.ConsentedAt.IsZero() || documents {
			return fmt.Errorf("consents: transcription %s %q, embedder %s, documents %v", s.Transcription.ConsentedAt,
				s.Transcription.ConsentedTo, s.Knowledge.Embedder.ConsentedAt, s.Documents.ConsentedAt)
		}
		return nil
	})

	step(sc, `^the configuration file is edited by hand to move the toolkit to "([^"]+)", and the change approved$`, func(ctx context.Context, url string) error {
		w, err := world()
		if err != nil {
			return err
		}
		path := filepath.Join(w.dir, "config.yaml")
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		data = append(data, []byte("toolkit:\n  url: "+url+"\n")...)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		// Kleia applies an outside change once the user approves it.
		if _, err := w.store.Load(ctx); err != nil {
			return err
		}
		_, err = w.store.Approve()
		return err
	})
	step(sc, `^Kleia builds the transcriber, the embedder and the document router from the settings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		s := w.store.Current()
		if s.Toolkit.URL == "" {
			return errors.New("the hand edit was not applied")
		}
		w.transcribe = remotetranscriber.Check(s)
		_, w.embed = embedder.Select(s, nil, nil, w.client.Embedder)
		w.readSent = &refusingTransport{}
		m := docling.Toolkit(s.Toolkit, docling.Options{HTTP: &http.Client{Transport: w.readSent}})
		r, _, err := docrouter.FromSettings(s.Documents, m)
		if err != nil {
			return err
		}
		_, w.read = r.Extract(ctx, onePagePDF("Budget"), "application/pdf")
		return nil
	})
	step(sc, `^the (transcriber|embedder) is refused with the code "([^"]+)"$`, func(which, code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		got := w.transcribe
		if which == "embedder" {
			got = w.embed
		}
		if c, ok := errcode.As(got); !ok || string(c.Code) != code {
			return fmt.Errorf("the %s answered %s, want %s", which, described(got), code)
		}
		return nil
	})
	step(sc, `^the document router reads no document through "([^"]+)", sending nothing$`, func(string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.read == nil {
			return errors.New("the document was read")
		}
		if n := w.readSent.count(); n != 0 {
			return fmt.Errorf("the router sent %d requests", n)
		}
		return nil
	})
}

func newToolkitSettingsWorld(ctx context.Context, at string) error {
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return fmt.Errorf("clock: %w", err)
	}
	dir, err := os.MkdirTemp("", "kleia-toolkit-settings-")
	if err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	w := &toolkitSettingsWorld{dir: dir, store: yamlconfig.New(filepath.Join(dir, "config.yaml")), now: now}
	w.secrets = &mutableSecrets{values: map[ports.SecretRef]string{}}
	w.client = toolkitgrpc.New(toolkitgrpc.Options{Dialer: w.dialled.dial, Secrets: w.secrets})
	tsx = w
	if _, err := w.store.Load(ctx); err != nil {
		return err
	}
	clock := func() time.Time { return w.now }
	w.toolkit = wails.NewToolkitService(wails.ToolkitDeps{
		Store: w.store, Now: clock, Health: w.client.Health, Info: w.client.CheckRevision, CheckKey: w.client.CheckKey, Secrets: w.secrets,
	})
	w.transcription = wails.NewTranscriptionService(wails.TranscriptionDeps{Store: w.store, Now: clock})
	w.knowledge = wails.NewKnowledgeService(wails.KnowledgeDeps{
		Store:    w.store,
		Now:      clock,
		Indexed:  func(context.Context) ([]ports.KnowledgeSource, error) { return nil, nil },
		Progress: func() knowledge.Progress { return knowledge.Progress{State: knowledge.Idle} },
	})
	// The registry the composition root builds: the toolkit's module remote
	// exactly when its endpoint leaves the machine.
	w.documents = wails.NewDocumentsService(wails.DocumentsDeps{
		Store: w.store,
		Now:   clock,
		Modules: func() []wails.DocumentModule {
			return []wails.DocumentModule{
				{ID: ports.KleiaToolkit, Remote: w.store.Current().Toolkit.LeavesMachine(), State: wails.DocumentModuleReady},
			}
		},
	})
	return nil
}

// toolkitUsedBy makes transcription, document analysis (PDF) and embedding
// choose the toolkit at t, each with a consent dated at (none when zero).
func toolkitUsedBy(s *ports.Settings, t ports.ToolkitSettings, at time.Time) {
	s.Toolkit = t
	s.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	s.Knowledge.Embedder = ports.KnowledgeEmbedder{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit}, Dimensions: 8, ConsentedAt: at,
	}
	s.Documents.Routes = map[ports.DocumentType][]string{ports.DocumentPDF: {ports.KleiaToolkit}}
	if !at.IsZero() {
		s.Transcription.ConsentedAt, s.Transcription.ConsentedTo = at, t.Provider().BaseURL
		s.Documents.ConsentedAt = map[string]time.Time{ports.KleiaToolkit: at}
	}
}

// toolkitReload reads the configuration file again, as Kleia does at start.
func toolkitReload(ctx context.Context) (ports.Settings, error) {
	if tsx == nil {
		return ports.Settings{}, errors.New("no toolkit settings: the Background declares them")
	}
	s, err := yamlconfig.New(filepath.Join(tsx.dir, "config.yaml")).Load(ctx)
	if err != nil {
		return ports.Settings{}, fmt.Errorf("loading the file: %w", err)
	}
	return s, nil
}
