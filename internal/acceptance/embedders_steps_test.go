package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/embedmodel/embedmodeltest"
	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Embedder steps (E16-5): the real embedder package, its local embedder on
// the fake llama-server and a local model server, its provider embedder on
// a local OpenAI-compatible server; failures go through the Wails
// classification, as the interface receives them.

type embeddersWorld struct {
	dir       string
	models    *embedmodeltest.Server
	spec      embedmodel.Spec
	runtime   func() (string, error)
	providers []ports.ProviderConfig
	keychain  map[ports.SecretRef]string
	choice    ports.KnowledgeEmbedder
	provider  *providerServer
	local     *embedder.Local
	used      ports.Embedder
	vectors   [][]float32
	err       error
}

// providerServer is an OpenAI-compatible /v1/embeddings: vectors of the
// fake embedder, or the status it is told.
type providerServer struct {
	*httptest.Server
	mu       sync.Mutex
	status   int
	requests []providerRequest
	// vectors, when set, answers the texts (the E38-14 fake toolkit);
	// nil answers vectors of 4 values.
	vectors func(texts []string) [][]float32
}

type providerRequest struct {
	auth, model, path string
	texts             []string
}

func newProviderServer() *providerServer {
	s := &providerServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.mu.Lock()
		s.requests = append(s.requests, providerRequest{auth: r.Header.Get("Authorization"), model: req.Model, path: r.URL.Path, texts: req.Input})
		status, vectors := s.status, s.vectors
		s.mu.Unlock()
		if status != 0 {
			http.Error(w, `{"error":{"message":"refused"}}`, status)
			return
		}
		data := []map[string]any{}
		for i := range req.Input {
			data = append(data, map[string]any{"index": i, "embedding": []float32{1, float32(i), 0, 0}})
		}
		if vectors != nil {
			for i, v := range vectors(req.Input) {
				data[i]["embedding"] = v
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	return s
}

var ebw *embeddersWorld

func (w *embeddersWorld) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := w.keychain[ref]; ok {
		return v, nil
	}
	return "", ports.ErrSecretNotFound
}

func (w *embeddersWorld) side(name string) string { return filepath.Join(w.dir, name) }

func initEmbedders(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		ebw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if ebw != nil {
			if ebw.local != nil {
				_ = ebw.local.Close()
			}
			if ebw.provider != nil {
				ebw.provider.Close()
			}
			if ebw.models != nil {
				ebw.models.Close()
			}
			_ = os.RemoveAll(ebw.dir)
		}
		return ctx, nil
	})
	world := func() (*embeddersWorld, error) {
		if ebw != nil {
			return ebw, nil
		}
		dir, err := os.MkdirTemp("", "kleia-embedders-")
		if err != nil {
			return nil, fmt.Errorf("temporary folder: %w", err)
		}
		exe, err := llamaservertest.Build()
		if err != nil {
			return nil, err
		}
		models := embedmodeltest.New(bytes.Repeat([]byte("GGUF"), 2000))
		ebw = &embeddersWorld{
			dir: dir, models: models, spec: models.Spec(), keychain: map[ports.SecretRef]string{},
			runtime: func() (string, error) { return exe, nil },
		}
		return ebw, nil
	}

	step(sc, `^no embedder is configured$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.choice = ports.KnowledgeEmbedder{}
		return nil
	})
	step(sc, `^the local model expects "([^"]*)" before a query and "([^"]*)" before a document$`, func(q, d string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.spec.QueryPrefix, w.spec.DocumentPrefix = q, d
		return nil
	})
	step(sc, `^the build embeds no llama-server runtime for the local embedder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.runtime = func() (string, error) { return llamaserver.Install(emptyFS{}, w.side("runtime")) }
		return nil
	})
	step(sc, `^the provider "([^"]+)" of the settings, whose key "([^"]+)" is in the keychain$`, func(id, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.provider = newProviderServer()
		ref := ports.SecretRef("provider/" + id)
		w.providers = append(w.providers, ports.ProviderConfig{ID: id, Kind: "openai", BaseURL: w.provider.URL + "/v1", APIKey: ref})
		w.keychain[ref] = key
		return nil
	})
	step(sc, `^the embedder chosen is the model "([^"]+)" of "([^"]+)", with (\d+) dimensions$`, func(model, provider string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.choice = ports.KnowledgeEmbedder{CapabilityChoice: ports.CapabilityChoice{Provider: provider, Model: model}, Dimensions: dims}
		return nil
	})
	step(sc, `^the provider answers (\d+)$`, func(status int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.provider.status = status
		return nil
	})

	embed := func(ctx context.Context, purpose ports.EmbedPurpose, texts ...string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.local == nil {
			w.local = embedder.NewLocal(embedder.LocalOptions{
				Model: w.spec, Models: embedmodel.New(w.side("models"), nil), Runtime: w.runtime,
				Env: []string{"FAKE_ARGS_FILE=" + w.side("args"), "FAKE_INPUTS_FILE=" + w.side("inputs")},
			})
		}
		w.used, w.err = embedder.Select(ports.Settings{Providers: w.providers, Knowledge: ports.KnowledgeSettings{Embedder: w.choice}}, w.local, w, nil)
		if w.used != nil {
			w.vectors, w.err = w.used.Embed(ctx, purpose, texts)
		}
		return nil
	}
	step(sc, `^Kleia embeds the documents "([^"]+)" and "([^"]+)"$`, func(ctx context.Context, a, b string) error {
		return embed(ctx, ports.EmbedDocument, a, b)
	})
	step(sc, `^Kleia embeds the query "([^"]+)"$`, func(ctx context.Context, q string) error {
		return embed(ctx, ports.EmbedQuery, q)
	})
	step(sc, `^the recorded llama-server response to three sentences is replayed$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		path := filepath.Join("..", "adapters", "embedder", "testdata", "recorded", "llamaserver_embeddings.cassette")
		client := &embedder.Client{HTTP: &http.Client{Transport: &cassette.Transport{Path: path}}}
		w.vectors, w.err = client.Embed(ctx, embedder.Target{BaseURL: "http://replay.invalid/v1", Dimensions: 768}, []string{
			"Le comité se réunit lundi pour le budget", "The committee meets on Monday about the budget", "Recette de la tarte aux pommes",
		})
		return nil
	})

	step(sc, `^the embedder used is the local one, with the model "([^"]+)" of (\d+) dimensions$`, func(id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.used != ports.Embedder(w.local) {
			return fmt.Errorf("embedder %T, want the local one", w.used)
		}
		if m := w.used.Model(); m != (ports.EmbeddingModel{ID: id, Dimensions: dims}) {
			return fmt.Errorf("model %+v", m)
		}
		return nil
	})
	step(sc, `^the model was downloaded into the models folder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(w.side("models"), w.spec.File)); err != nil {
			return fmt.Errorf("model: %w", err)
		}
		return nil
	})
	step(sc, `^the local server runs with that model$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		args, err := os.ReadFile(w.side("args"))
		if err != nil {
			return fmt.Errorf("arguments: %w", err)
		}
		if !strings.Contains(string(args), "--model\n"+filepath.Join(w.side("models"), w.spec.File)) || !w.local.Running() {
			return fmt.Errorf("server arguments:\n%s", args)
		}
		return nil
	})
	step(sc, `^(\d+) vectors of (\d+) values come back$`, func(n, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("embedding failed: %w", w.err)
		}
		if len(w.vectors) != n || len(w.vectors[0]) != dims {
			return fmt.Errorf("%d vectors of %d values", len(w.vectors), len(w.vectors[0]))
		}
		return nil
	})
	step(sc, `^the local server received the texts:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(w.side("inputs"))
		if err != nil {
			return fmt.Errorf("inputs: %w", err)
		}
		var want []string
		for _, row := range table.Rows {
			want = append(want, row.Cells[0].Value)
		}
		if got := strings.TrimRight(string(data), "\n"); got != strings.Join(want, "\n") {
			return fmt.Errorf("texts:\n%s", got)
		}
		return nil
	})
	step(sc, `^the provider received (\d+) requests?, authorised with "([^"]+)", for the model "([^"]+)"$`, func(n int, key, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("embedding failed: %w", w.err)
		}
		reqs := w.provider.requests
		if len(reqs) != n || reqs[0].auth != "Bearer "+key || reqs[0].model != model {
			return fmt.Errorf("requests %+v", reqs)
		}
		return nil
	})
	step(sc, `^the embedder names the model "([^"]+)"$`, func(id string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.used.Model().ID; got != id {
			return fmt.Errorf("model %s", got)
		}
		return nil
	})
	step(sc, `^the embedding fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err == nil {
			return errors.New("the embedding succeeded")
		}
		if got := wails.Classify(w.err).Code; string(got) != code {
			return fmt.Errorf("code %s, want %s (%w)", got, code, w.err)
		}
		return nil
	})
	ollama := func(ctx context.Context, cassetteName, model string, texts []string) error {
		w, err := world()
		if err != nil {
			return err
		}
		path := filepath.Join("..", "adapters", "embedder", "testdata", "recorded", cassetteName+".cassette")
		p, err := embedder.NewProvider(embedder.ProviderOptions{
			Provider: ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: "http://localhost:11434/v1", Local: true},
			Model:    model, Dimensions: 768,
			Client: &embedder.Client{HTTP: &http.Client{Transport: &cassette.Transport{Path: path}}},
		})
		if err != nil {
			return err
		}
		w.used = p
		w.vectors, w.err = p.Embed(ctx, ports.EmbedDocument, texts)
		return nil
	}
	step(sc, `^the recorded Ollama response to three sentences is replayed through the provider embedder$`, func(ctx context.Context) error {
		return ollama(ctx, "ollama_embeddings", "nomic-embed-text", []string{
			"The committee meets on Monday about the budget", "Budget meeting with the committee on Monday", "Apple pie recipe",
		})
	})
	step(sc, `^the recorded Ollama response for an unknown model is replayed through the provider embedder$`, func(ctx context.Context) error {
		return ollama(ctx, "ollama_unknown_model", "no-such-embedding-model", []string{"The committee meets on Monday about the budget"})
	})
	step(sc, `^the index knows them as the model "([^"]+)"$`, func(id string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.used.Model().ID; got != id {
			return fmt.Errorf("model %q, want %q", got, id)
		}
		return nil
	})
	step(sc, `^the first sentence is closer to its paraphrase than to an unrelated sentence$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("replay failed: %w", w.err)
		}
		dot := func(a, b []float32) (s float64) {
			for i := range a {
				s += float64(a[i]) * float64(b[i])
			}
			return s
		}
		if same, other := dot(w.vectors[0], w.vectors[1]), dot(w.vectors[0], w.vectors[2]); same <= other {
			return fmt.Errorf("similarity %.3f to the paraphrase, %.3f to the unrelated sentence", same, other)
		}
		return nil
	})
	step(sc, `^the French sentence is closer to its English translation than to an unrelated sentence$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("replay failed: %w", w.err)
		}
		dot := func(a, b []float32) (s float64) {
			for i := range a {
				s += float64(a[i]) * float64(b[i])
			}
			return s
		}
		if same, other := dot(w.vectors[0], w.vectors[1]), dot(w.vectors[0], w.vectors[2]); same <= other {
			return fmt.Errorf("similarity %.3f to the translation, %.3f to the unrelated sentence", same, other)
		}
		return nil
	})
}

// emptyFS is a build payload without any runtime.
type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }
