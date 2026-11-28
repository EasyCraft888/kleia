package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Toolkit embedder steps (E38-14, E45-1, ADR 0065, 0084): the semantic
// search settings service of the E16-8 steps, rebuilt with the probe the
// composition root wires (the gateway's Embeddings.Model for the toolkit),
// and the indexer and knowledge.search tool on a real SQLite index, whose
// embedder is embedder.Select of the saved settings, the toolkit's built
// by the desktop's gateway client. The toolkit is the real gateway on an
// in-memory listener (fakeGateway), its embeddings upstream a fake
// OpenAI-compatible /v1/embeddings server on loopback (providerServer);
// the provider "openai" of the Background is moved to another such server,
// so that a fallback to it is seen.

type toolkitEmbedderWorld struct {
	toolkit, second *fakeGateway
	elsewhere       *providerServer // the provider "openai"
	client          *toolkitgrpc.Client

	index     *sqlite.Knowledge
	ix        *knowledge.Indexer
	found     knowledge.Results
	searchErr error
}

var tkw *toolkitEmbedderWorld

// fakeToolkit is the gateway over a fake upstream answering vectors of
// dims values.
func fakeToolkit(dims int) (*fakeGateway, error) {
	return startGateway(fakeUpstream(dims))
}

// fakeUpstream is a loopback /v1/embeddings server answering the fake
// embedder's vectors of dims values.
func fakeUpstream(dims int) *providerServer {
	s := newProviderServer()
	fake := embeddertest.New(ports.EmbeddingModel{ID: "toolkit", Dimensions: dims})
	s.vectors = func(texts []string) [][]float32 {
		v, _ := fake.Embed(context.Background(), ports.EmbedDocument, texts)
		return v
	}
	return s
}

func (w *toolkitEmbedderWorld) requests(s *providerServer) []providerRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]providerRequest(nil), s.requests...)
}

// embedderOf is the embedder of the saved settings, as the composition
// root's knowledgeEngine.current selects it.
func (w *toolkitEmbedderWorld) embedderOf() (ports.Embedder, error) {
	return embedder.Select(ksv.store.Current(), nil, nil, w.client.Embedder)
}

// probe is the "Test" of an embedder, as the composition root's
// knowledgeEngine.probe wires it.
func (w *toolkitEmbedderWorld) probe(ctx context.Context, p ports.ProviderConfig, model string) (int, error) {
	if p.ID == ports.KleiaToolkit {
		return w.client.ProbeEmbeddings(ctx, ksv.store.Current().Toolkit, model)
	}
	return embedder.Probe(ctx, embedder.ProbeOptions{Provider: p, Model: model})
}

// upstream is the embeddings upstream of the scenario's toolkit.
func (w *toolkitEmbedderWorld) upstream() (*providerServer, error) {
	if w.toolkit.upstream == nil {
		return nil, errors.New("the toolkit has no embeddings upstream")
	}
	return w.toolkit.upstream, nil
}

// openIndex opens the SQLite index of the scenario once.
func (w *toolkitEmbedderWorld) openIndex(ctx context.Context) error {
	if w.index != nil {
		return nil
	}
	index, err := sqlite.OpenKnowledge(ctx, filepath.Join(ksv.dir, "knowledge"), nil)
	if err != nil {
		return err
	}
	w.index = index
	return nil
}

// indexer is an indexer of the scenario's sources into its index, with the
// embedder emb returns.
func (w *toolkitEmbedderWorld) indexer(emb func() (ports.Embedder, error)) *knowledge.Indexer {
	return knowledge.New(knowledge.Deps{
		Index:     w.index,
		Embedder:  emb,
		Sources:   func() []scope.FileSource { return scope.FileSources(ksv.store.Current().Knowledge) },
		Protected: appdirs.In(filepath.Join(ksv.dir, "Kleia")).Protected(),
		Code:      embedder.Code,
	})
}

func initToolkitEmbedder(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tkw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tkw != nil {
			for _, g := range []*fakeGateway{tkw.toolkit, tkw.second} {
				if g != nil {
					g.Close()
				}
			}
			if tkw.elsewhere != nil {
				tkw.elsewhere.Close()
			}
			_ = tkw.client.Close()
			if tkw.index != nil {
				_ = tkw.index.Close()
			}
		}
		return ctx, nil
	})
	world := func() (*toolkitEmbedderWorld, error) {
		if tkw == nil || ksv == nil {
			return nil, errors.New("no toolkit: the Background declares it")
		}
		return tkw, nil
	}
	save := func(change func(*ports.Settings)) error {
		s := ksv.store.Current()
		change(&s)
		return ksv.store.Save(s)
	}

	step(sc, `^a fake Kleia toolkit on this computer serves vectors of (\d+) values$`, func(dims int) error {
		if ksv == nil {
			return errors.New("no settings: the Background declares them")
		}
		toolkit, err := fakeToolkit(dims)
		if err != nil {
			return err
		}
		w := &toolkitEmbedderWorld{toolkit: toolkit, elsewhere: fakeUpstream(dims), client: newToolkitClient()}
		tkw = w
		if err := save(func(s *ports.Settings) {
			s.Toolkit = ports.ToolkitSettings{URL: w.toolkit.url}
			for i := range s.Providers {
				if s.Providers[i].ID == "openai" {
					s.Providers[i].BaseURL, s.Providers[i].APIKey = w.elsewhere.URL+"/v1", ""
				}
			}
		}); err != nil {
			return err
		}
		ksv.deps.Probe = w.probe
		ksv.service = wails.NewKnowledgeService(ksv.deps)
		return nil
	})
	step(sc, `^the toolkit is at "([^"]+)", (trusted|not trusted)$`, func(url, trust string) error {
		if _, err := world(); err != nil {
			return err
		}
		return save(func(s *ports.Settings) { s.Toolkit = ports.ToolkitSettings{URL: url, Trusted: trust == "trusted"} })
	})
	step(sc, `^the fake Kleia toolkit is stopped$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.toolkit.stop()
		return nil
	})
	step(sc, `^the fake Kleia toolkit has no embeddings upstream$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.toolkit.withoutEmbeddings()
	})
	step(sc, `^the toolkit URL of the settings moves to a second fake toolkit on this computer$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.second, err = fakeToolkit(8); err != nil {
			return err
		}
		return save(func(s *ports.Settings) { s.Toolkit.URL = w.second.url })
	})

	step(sc, `^the user tests the toolkit embedder, with no model and no size given$`, func(ctx context.Context) error {
		if _, err := world(); err != nil {
			return err
		}
		e := ksv.e38
		out, err := ksv.service.TestEmbedder(ctx, wails.KnowledgeEmbedderView{Provider: ports.KleiaToolkit})
		e.err = err
		if err == nil {
			if e.tested, err = json.Marshal(out); err != nil {
				return fmt.Errorf("the test view is not JSON: %w", err)
			}
		}
		return nil
	})
	step(sc, `^the user (?:chooses|chose) the toolkit embedder, with no model, with (\d+) dimensions$`, func(dims int) error {
		if _, err := world(); err != nil {
			return err
		}
		return ksv.service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: ports.KleiaToolkit, Dimensions: dims})
	})
	step(sc, `^the user chose the toolkit embedder, with the model "([^"]+)", with (\d+) dimensions$`, func(model string, dims int) error {
		if _, err := world(); err != nil {
			return err
		}
		return ksv.service.SetEmbedder(wails.KnowledgeEmbedderView{Provider: ports.KleiaToolkit, Model: model, Dimensions: dims})
	})
	step(sc, `^the source "([^"]+)" holds the file "([^"]+)" reading "([^"]+)"$`, func(folder, file, text string) error {
		if _, err := world(); err != nil {
			return err
		}
		dir := filepath.Join(ksv.dir, folder)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("folder: %w", err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
			return fmt.Errorf("file: %w", err)
		}
		return ksv.service.AddScopeSources(scope.DefaultID, []string{dir})
	})
	step(sc, `^Kleia indexes the sources through the configured embedder$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.openIndex(ctx); err != nil {
			return err
		}
		if w.ix == nil {
			w.ix = w.indexer(w.embedderOf)
		}
		_ = w.ix.Run(ctx) // a failure is in the progress
		return nil
	})
	// An index an earlier Kleia built with its embedded embedder (E38-17):
	// the same sources, embedded by a model of that id.
	step(sc, `^an earlier Kleia indexed the sources with its embedded model "([^"]+)" of (\d+) values$`, func(ctx context.Context, model string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.openIndex(ctx); err != nil {
			return err
		}
		old := embeddertest.New(ports.EmbeddingModel{ID: model, Dimensions: dims})
		ix := w.indexer(func() (ports.Embedder, error) { return old, nil })
		if err := ix.Run(ctx); err != nil {
			return fmt.Errorf("the earlier pass: %w", err)
		}
		return nil
	})
	step(sc, `^the model searches the knowledge for "([^"]+)" through the configured embedder$`, func(ctx context.Context, query string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.openIndex(ctx); err != nil {
			return err
		}
		search := knowledge.NewSearch(knowledge.SearchDeps{Index: w.index, Embedder: w.embedderOf, Scope: func(context.Context) (ports.KnowledgeScope, error) {
			return scope.Active(ksv.store.Current().Knowledge), nil
		}})
		args, _ := json.Marshal(map[string]any{"query": query})
		w.found = knowledge.Results{}
		// A failure is the outcome steps' to read.
		out, searchErr := search.Run(ctx, args)
		if w.searchErr = searchErr; searchErr == nil {
			return json.Unmarshal(out.Data, &w.found)
		}
		return nil
	})
	step(sc, `^the search through the configured embedder fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if c, ok := errcode.As(w.searchErr); !ok || string(c.Code) != code {
			return fmt.Errorf("knowledge.search answered %+v, want the code %s: %w", w.found, code, w.searchErr)
		}
		return nil
	})

	step(sc, `^the toolkit received (\d+) embedding requests?, without credential, for the model "([^"]+)"$`, func(n int, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls := w.toolkit.embedCalls()
		if len(calls) != n {
			return fmt.Errorf("the gateway received %d Embed calls, want %d: %+v", len(calls), n, w.toolkit.received())
		}
		if err := withoutCredential(calls); err != nil {
			return err
		}
		up, err := w.upstream()
		if err != nil {
			return err
		}
		return upstreamRequests(w.requests(up), model)
	})
	step(sc, `^the gateway received (\d+) calls? of "([^"]+)" after its "([^"]+)", and no other, without credential$`, func(n int, method, first string) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls, err := after(w.toolkit.received(), first)
		if err != nil {
			return err
		}
		for _, c := range calls {
			if methodName(c.method) != method {
				return fmt.Errorf("the gateway received %s", c.method)
			}
		}
		if len(calls) != n {
			return fmt.Errorf("the gateway received %d calls, want %d", len(calls), n)
		}
		return withoutCredential(calls)
	})
	step(sc, `^the gateway received only "([^"]+)" calls after its "([^"]+)", without credential$`, func(method, first string) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls, err := after(w.toolkit.received(), first)
		if err != nil {
			return err
		}
		if len(calls) == 0 {
			return errors.New("the gateway received no call")
		}
		for _, c := range calls {
			if methodName(c.method) != method {
				return fmt.Errorf("the gateway received %s", c.method)
			}
		}
		return withoutCredential(calls)
	})
	step(sc, `^the embeddings upstream embedded only the probe text "([^"]+)", for the model "([^"]+)"$`, func(text, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		up, err := w.upstream()
		if err != nil {
			return err
		}
		reqs := w.requests(up)
		if err := upstreamRequests(reqs, model); err != nil {
			return err
		}
		for _, r := range reqs {
			if len(r.texts) != 1 || r.texts[0] != text {
				return fmt.Errorf("the upstream embedded %q, want only %q", r.texts, text)
			}
		}
		return nil
	})
	step(sc, `^every request the embeddings upstream received was for the model "([^"]+)"$`, func(model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		up, err := w.upstream()
		if err != nil {
			return err
		}
		return upstreamRequests(w.requests(up), model)
	})
	step(sc, `^the embeddings upstream received no request$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		up, err := w.upstream()
		if err != nil {
			return err
		}
		if reqs := w.requests(up); len(reqs) != 0 {
			return fmt.Errorf("the upstream received %+v", reqs)
		}
		return nil
	})
	step(sc, `^the toolkit received no embedding request$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if calls := w.toolkit.embedCalls(); len(calls) != 0 {
			return fmt.Errorf("the gateway received %d Embed calls", len(calls))
		}
		if up := w.toolkit.upstream; up != nil {
			if reqs := w.requests(up); len(reqs) != 0 {
				return fmt.Errorf("the upstream received %+v", reqs)
			}
		}
		return nil
	})
	step(sc, `^the second toolkit received the embedding requests, and the first none$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if calls := w.toolkit.embedCalls(); len(calls) != 0 {
			return fmt.Errorf("the first toolkit received %d Embed calls", len(calls))
		}
		if calls := w.second.embedCalls(); len(calls) == 0 {
			return errors.New("the second toolkit received no Embed call")
		}
		return nil
	})
	step(sc, `^nothing was embedded by another provider$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if reqs := w.requests(w.elsewhere); len(reqs) != 0 {
			return fmt.Errorf("the provider openai received %+v", reqs)
		}
		return nil
	})
	step(sc, `^the index holds (\d+) passages? of the model "([^"]+)"$`, func(ctx context.Context, n int, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.ix != nil {
			if p := w.ix.Progress(); p.Error != "" {
				return fmt.Errorf("the pass failed with %s", p.Error)
			}
		}
		m, err := w.index.Model(ctx)
		if err != nil {
			return err
		}
		if m.ID != model {
			return fmt.Errorf("the index is of the model %+v, want %s", m, model)
		}
		sources, err := w.index.Sources(ctx)
		if err != nil {
			return err
		}
		chunks := 0
		for _, s := range sources {
			chunks += s.Chunks
		}
		if chunks != n {
			return fmt.Errorf("the index holds %d passages, want %d: %+v", chunks, n, sources)
		}
		return nil
	})
	step(sc, `^the search finds "([^"]+)" first, by meaning$`, func(file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.searchErr != nil {
			return fmt.Errorf("knowledge.search failed: %w", w.searchErr)
		}
		if w.found.KeywordOnly || len(w.found.Results) == 0 || filepath.Base(w.found.Results[0].Source) != file {
			return fmt.Errorf("the search found %+v", w.found)
		}
		return nil
	})
	step(sc, `^the indexing pass fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if p := w.ix.Progress(); p.State != knowledge.Failed || string(p.Error) != code {
			return fmt.Errorf("the pass ended %+v, want failed with %s", p, code)
		}
		return nil
	})
	step(sc, `^the configuration file chooses the toolkit embedder, with no model, with (\d+) dimensions$`, func(ctx context.Context, dims int) error {
		s, err := knowledgeReload(ctx)
		if err != nil {
			return err
		}
		if e := s.Knowledge.Embedder; e.Provider != ports.KleiaToolkit || e.Model != "" || e.Dimensions != dims {
			return fmt.Errorf("embedder %+v", e)
		}
		return nil
	})
	step(sc, `^the configuration file records no consent to the embedder$`, func(ctx context.Context) error {
		s, err := knowledgeReload(ctx)
		if err != nil {
			return err
		}
		if at := s.Knowledge.Embedder.ConsentedAt; !at.IsZero() {
			return fmt.Errorf("consent recorded on %s", at.Format(time.RFC3339))
		}
		return nil
	})
	step(sc, `^the test fails with the code "([^"]+)"$`, func(code string) error {
		if _, err := world(); err != nil {
			return err
		}
		e := ksv.e38
		if e.err == nil {
			return fmt.Errorf("the test succeeded: %s", e.tested)
		}
		c, ok := errcode.As(e.err)
		if !ok {
			c = wails.Classify(e.err)
		}
		if string(c.Code) != code {
			return fmt.Errorf("error %s, want the code %s", described(e.err), code)
		}
		return nil
	})
	step(sc, `^the application log records (\d+) failures? of the "([^"]+)" provider "([^"]+)" with the code "([^"]+)"$`, func(n int, capability, provider, code string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var failures []map[string]any
		for _, r := range records {
			if r["msg"] == "provider call failed" {
				failures = append(failures, r)
			}
		}
		if len(failures) != n {
			return fmt.Errorf("%d provider failures logged, want %d: %v", len(failures), n, records)
		}
		for _, r := range failures {
			if r["capability"] != capability || r["provider"] != provider || r["code"] != code {
				return fmt.Errorf("logged %v, want capability=%s provider=%s code=%s", r, capability, provider, code)
			}
		}
		return nil
	})
}
