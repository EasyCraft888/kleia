package acceptance_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/modules/providers/catalog"
	"github.com/easycraft/kleia/internal/ports"
)

type providerModelsWorld struct {
	dir     string
	ollama  *httptest.Server
	store   *yamlconfig.Store
	secrets keychain
	models  *catalog.Catalog
	service *wails.SettingsService
	test    wails.ProviderTestView
	failure error
	conv    ports.Conversation
	// compatible is the OpenAI-compatible server of the connection tests
	// (F1-4); its requests and Ollama's are recorded.
	compatible *httptest.Server
	asked      requestLog
	// askedBefore: the requests the Ollama server had received when the
	// scenery's connection test ended.
	askedBefore int
	// testStart and testEnd bound the user's connection test.
	testStart, testEnd time.Time
}

// requestLog records the requests the fake servers receive, as
// "<server> <method> <path>".
type requestLog struct {
	mu       sync.Mutex
	requests []string
}

func (log *requestLog) add(server string, request *http.Request) {
	log.mu.Lock()
	defer log.mu.Unlock()
	log.requests = append(log.requests, server+" "+request.Method+" "+request.URL.Path)
}

// of returns the requests a server received, as "<method> <path>".
func (log *requestLog) of(server string) []string {
	log.mu.Lock()
	defer log.mu.Unlock()
	var out []string
	for _, request := range log.requests {
		if rest, ok := strings.CutPrefix(request, server+" "); ok {
			out = append(out, rest)
		}
	}
	return out
}

// initProviderModels drives the settings through their service, on the real
// catalog, against a fake Ollama server.
func initProviderModels(sc *godog.ScenarioContext) {
	var w *providerModelsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-provider-models")
		w = &providerModelsWorld{dir: dir, secrets: keychain{}}
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w.ollama != nil {
			w.ollama.Close()
		}
		if w.compatible != nil {
			w.compatible.Close()
		}
		_ = os.RemoveAll(w.dir)
		return ctx, nil
	})
	step(sc, `^an Ollama server offering "([^"]+)" and the embedding model "([^"]+)"$`, func(chat, embedder string) error {
		tags := fmt.Sprintf(`{"models":[{"name":%q,"capabilities":["completion","tools"]},{"name":%q,"capabilities":["embedding"]}]}`, chat, embedder)
		w.ollama = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			w.asked.add("ollama", r)
			if r.URL.Path != "/api/tags" {
				http.NotFound(rw, r)
				return
			}
			_, _ = rw.Write([]byte(tags))
		}))
		w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		if _, err := w.store.Load(context.Background()); err != nil {
			return err
		}
		s := w.store.Current()
		s.Providers = append(s.Providers, ports.ProviderConfig{ID: "ollama", Kind: "openai", BaseURL: w.ollama.URL + "/v1", Local: true})
		if err := w.store.Save(s); err != nil {
			return err
		}
		w.models = catalog.New(w.store.Current, w.secrets)
		w.service = wails.WithModelLister(wails.NewSettingsService(w.store, w.secrets, nil, nil), w.models)
		return nil
	})
	step(sc, `^the Ollama server is stopped$`, func() {
		w.ollama.Close()
	})
	step(sc, `^an Anthropic key is saved and no default model is set$`, func() error {
		// Written as saved, not through SaveProviderKey: saving a key tests
		// it (F1-4), and Anthropic's server is not on this computer.
		s := w.store.Current()
		s.Providers = append(s.Providers, ports.ProviderConfig{ID: "anthropic", Kind: "anthropic", APIKey: "provider/anthropic"})
		w.secrets["provider/anthropic"] = "sk-ant-api03-abcdefgh7f3a"
		if err := w.store.Save(s); err != nil {
			return err
		}
		if d := w.store.Current().DefaultModel; d != "" {
			return fmt.Errorf("default model %q", d)
		}
		return nil
	})
	step(sc, `^the settings list the models of "([^"]+)"$`, func(id string) {
		w.test, w.failure = w.service.TestProvider(context.Background(), id)
	})
	step(sc, `^the models listed are "([^"]+)"$`, func(want string) error {
		if w.failure != nil || !w.test.OK || !slices.Equal(w.test.Models, strings.Split(want, ", ")) {
			return fmt.Errorf("listed %+v, %w", w.test, w.failure)
		}
		return nil
	})
	step(sc, `^the listing fails with the error code "([^"]+)"$`, func(code string) error {
		if w.failure != nil || w.test.OK || w.test.Error == nil || string(w.test.Error.Code) != code {
			return fmt.Errorf("test %+v, %w", w.test, w.failure)
		}
		return nil
	})
	initConnectionTest(sc, func() *providerModelsWorld { return w })
	step(sc, `^the user picks "([^"]+)" for "([^"]+)"$`, func(model, id string) error {
		return w.service.SaveProviderModels(id, []string{model})
	})
	step(sc, `^a new conversation uses "([^"]+)" with "([^"]+)"$`, func(provider, model string) error {
		def, ok := w.models.Default()
		if !ok || def.Provider != provider || def.Model != model {
			return fmt.Errorf("default %+v %v", def, ok)
		}
		return nil
	})
	step(sc, `^a conversation started on "([^"]+)" with "([^"]+)"$`, func(provider, model string) {
		now := time.Now()
		w.conv = ports.Conversation{ID: "c1", Provider: provider, Model: model, CreatedAt: now, UpdatedAt: now}
	})
	step(sc, `^the conversation continues with "([^"]+)" and "([^"]+)"$`, func(provider, model string) error {
		ctx := context.Background()
		store, err := openStore(ctx, ":memory:")
		if err != nil {
			return err
		}
		defer func() { _ = store.Close() }()
		if err := store.Save(ctx, w.conv); err != nil {
			return err
		}
		manager, err := session.New(session.Deps{Store: store, Models: w.models})
		if err != nil {
			return err
		}
		sel, ok, err := manager.Selection(ctx, w.conv.ID)
		if err != nil || !ok || sel.Provider != provider || sel.Model.Model != model {
			return fmt.Errorf("selection %+v %v: %w", sel, ok, err)
		}
		return nil
	})
	step(sc, `^the settings show the default model "([^"]+)"$`, func(want string) error {
		if got := w.service.Get(context.Background()).DefaultModel; got != want {
			return fmt.Errorf("default model %q", got)
		}
		return nil
	})
}
