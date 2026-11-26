package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"go.yaml.in/yaml/v3"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Vector store choice steps (E38-12): the choice of the semantic index's
// store, its key and its connection test, on the Wails KnowledgeService of
// the semantic search settings steps (its Background builds the service),
// and on the fake Qdrant server of the E38-11 steps.
//
// What E38-12 adds is reached by name, so that the steps compile before it
// exists and fail on its absence:
//
//   - KnowledgeService.SetStore(view), TestStore(ctx, view) and
//     SetStoreKey(ctx, key), the view sent as the interface sends it, in
//     JSON: {kind: "qdrant" | "" (the local index), url, collection,
//     trusted};
//   - the store of Get, in JSON: store {kind, url, collection, trusted,
//     consentedAt, error};
//   - KnowledgeDeps.Secrets (a wails.SecretStore), the keychain the key is
//     written to, and KnowledgeDeps.CheckStore, a func(context.Context,
//     ports.KnowledgeStore) error: the composition root wires it to the
//     read-only Check of a Qdrant index opened on that store; the steps wire
//     it to the same Check of the real adapter (qdrant.Index), opened through
//     the E38-11 seam on the store's URL, APIKey and Collection;
//   - the knowledge.store section of config.yaml, read as the user reads it.

// storeChoiceWorld is the E38-12 part of a semantic search settings
// scenario.
type storeChoiceWorld struct {
	missing  map[string]string // the E38-12 dependencies KnowledgeDeps lacks, by field
	keychain *mutableSecrets

	tested  bool
	testErr error
	mark    int // the Qdrant requests received before the test
}

// newStoreChoiceWorld fills the keychain and the connection check of deps,
// if KnowledgeDeps has them.
func newStoreChoiceWorld(deps *wails.KnowledgeDeps) *storeChoiceWorld {
	w := &storeChoiceWorld{missing: map[string]string{}, keychain: &mutableSecrets{values: map[ports.SecretRef]string{}}}
	v := reflect.ValueOf(deps).Elem()

	if f := v.FieldByName("Secrets"); !f.IsValid() {
		w.missing["Secrets"] = "wails.KnowledgeDeps has no Secrets, the keychain the Qdrant key is written to"
	} else if !reflect.TypeOf(w.keychain).AssignableTo(f.Type()) {
		w.missing["Secrets"] = fmt.Sprintf("wails.KnowledgeDeps.Secrets is %s, want a wails.SecretStore", f.Type())
	} else {
		f.Set(reflect.ValueOf(w.keychain))
	}

	f := v.FieldByName("CheckStore")
	switch {
	case !f.IsValid():
		w.missing["CheckStore"] = "wails.KnowledgeDeps has no CheckStore, the connection test of a store"
	case f.Kind() != reflect.Func || f.Type().NumIn() != 2 || f.Type().In(0) != reflect.TypeFor[context.Context]() ||
		f.Type().In(1).Kind() != reflect.Struct || f.Type().NumOut() != 1 || f.Type().Out(0) != reflect.TypeFor[error]():
		w.missing["CheckStore"] = fmt.Sprintf("wails.KnowledgeDeps.CheckStore is %s, want func(context.Context, ports.KnowledgeStore) error", f.Type())
	default:
		t := f.Type()
		f.Set(reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
			err := w.check(args[0].Interface().(context.Context), args[1]) //nolint:forcetypeassert // the type is checked above
			if err == nil {
				return []reflect.Value{reflect.Zero(t.Out(0))}
			}
			return []reflect.Value{reflect.ValueOf(&err).Elem()}
		}))
	}
	return w
}

// ready fails when KnowledgeDeps lacks the field the step needs.
func (w *storeChoiceWorld) ready(field string) error {
	if m, ok := w.missing[field]; ok {
		return errors.New(m)
	}
	return nil
}

// storeChecker is the read-only connection test of a Qdrant index (E38-12).
type storeChecker interface {
	Check(ctx context.Context) error
}

// check opens the Qdrant index of a ports.KnowledgeStore (read by field)
// and runs its Check, as the composition root does.
func (w *storeChoiceWorld) check(ctx context.Context, store reflect.Value) error {
	field := func(name string) (string, error) {
		f := store.FieldByName(name)
		if !f.IsValid() || f.Kind() != reflect.String {
			return "", fmt.Errorf("ports.KnowledgeStore has no string field %s", name)
		}
		return f.String(), nil
	}
	url, err := field("URL")
	if err != nil {
		return err
	}
	key, err := field("APIKey")
	if err != nil {
		return err
	}
	collection, err := field("Collection")
	if err != nil {
		return err
	}
	idx, err := openQdrantIndex(qdrantRig{url: url, apiKey: ports.SecretRef(key), secrets: w.keychain,
		collection: collection, client: &http.Client{Timeout: 5 * time.Second}, now: func() time.Time { return qdrantNow }})
	if err != nil {
		return err
	}
	if c, ok := idx.(io.Closer); ok {
		defer func() { _ = c.Close() }()
	}
	checker, ok := idx.(storeChecker)
	if !ok {
		return fmt.Errorf("the Qdrant index %T has no Check(ctx) error", idx)
	}
	return checker.Check(ctx) //nolint:wrapcheck // the code is the outcome
}

// storeView is a store as the interface sends it.
func storeView(url, collection string, trusted bool) map[string]any {
	return map[string]any{"kind": "qdrant", "url": url, "collection": collection, "trusted": trusted}
}

// fileStore is the knowledge.store section of the configuration file, as
// the user reads it; nil when absent. The file must load.
func fileStore(ctx context.Context) (map[string]any, error) {
	if _, err := knowledgeReload(ctx); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(ksv.dir, "config.yaml"))
	if err != nil {
		return nil, fmt.Errorf("reading the file: %w", err)
	}
	var doc struct {
		Knowledge struct {
			Store map[string]any `yaml:"store"`
		} `yaml:"knowledge"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("the file is not YAML: %w", err)
	}
	return doc.Knowledge.Store, nil
}

// qdrantReadRequest tells whether a request only reads the server.
func qdrantReadRequest(r qdrantRequest) bool {
	path, _, _ := strings.Cut(r.path, "?")
	switch r.method {
	case http.MethodGet:
		return true
	case http.MethodPost:
		return strings.HasSuffix(path, "/points/scroll") || strings.HasSuffix(path, "/points/query") ||
			strings.HasSuffix(path, "/points/count") || strings.HasSuffix(path, "/points")
	}
	return false
}

func initStoreChoice(sc *godog.ScenarioContext) {
	world := func() (*storeChoiceWorld, error) {
		if ksv == nil || ksv.e38s == nil {
			return nil, errors.New("no settings: the Background declares them")
		}
		return ksv.e38s, nil
	}
	server := func() (*qdrantFake, error) {
		if qdw == nil || qdw.fake == nil {
			return nil, errors.New("no Qdrant server: a Given starts it")
		}
		return qdw.fake, nil
	}

	// Actions.
	step(sc, `^the user (?:chooses|chose) the Qdrant store "([^"]+)"(?: with the collection "([^"]+)")?(?:, (trusted|not trusted))?$`, func(url, collection, trust string) error {
		if _, err := world(); err != nil {
			return err
		}
		_, err := knowledgeCall(ksv.service, "SetStore", storeView(url, collection, trust == "trusted"))
		if err != nil {
			return fmt.Errorf("saving the store: %s", described(err))
		}
		return nil
	})
	step(sc, `^the user (?:saves|saved) the Qdrant key "([^"]+)"$`, func(ctx context.Context, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.ready("Secrets"); err != nil {
			return err
		}
		if _, err := knowledgeCall(ksv.service, "SetStoreKey", ctx, key); err != nil {
			return fmt.Errorf("saving the key: %s", described(err))
		}
		return nil
	})
	step(sc, `^the user tests the connection to that Qdrant server with the collection "([^"]+)"$`, func(ctx context.Context, collection string) error {
		w, err := world()
		if err != nil {
			return err
		}
		fake, err := server()
		if err != nil {
			return err
		}
		if err := w.ready("CheckStore"); err != nil {
			return err
		}
		if !reflect.ValueOf(ksv.service).MethodByName("TestStore").IsValid() {
			return errors.New("wails.KnowledgeService has no method TestStore")
		}
		w.mark = fake.count()
		_, w.testErr = knowledgeCall(ksv.service, "TestStore", ctx, storeView(fake.url(), collection, false))
		w.tested = true
		return nil
	})

	// The state of the Qdrant server.
	step(sc, `^the Qdrant server holds no collection "([^"]+)"$`, func(name string) error {
		fake, err := server()
		if err != nil {
			return err
		}
		if fake.collection(name) != nil {
			return fmt.Errorf("the Qdrant server holds the collection %q", name)
		}
		return nil
	})
	step(sc, `^the Qdrant server holds the collection "([^"]+)" of Kleia$`, func(ctx context.Context, name string) error {
		fake, err := server()
		if err != nil {
			return err
		}
		idx, err := openQdrantIndex(qdrantRig{url: fake.url(), apiKey: qdrantKeyRef,
			secrets:    &mutableSecrets{values: map[ports.SecretRef]string{qdrantKeyRef: fake.key}},
			collection: name, client: fake.srv.Client(), now: func() time.Time { return qdrantNow }})
		if err != nil {
			return fmt.Errorf("opening Kleia's index: %w", err)
		}
		if c, ok := idx.(io.Closer); ok {
			defer func() { _ = c.Close() }()
		}
		if _, err := idx.SetModel(ctx, ports.EmbeddingModel{ID: "fake-embedder", Dimensions: 64}); err != nil {
			return fmt.Errorf("creating Kleia's collection: %w", err)
		}
		return nil
	})
	step(sc, `^the Qdrant server holds a collection "([^"]+)" of another tool$`, func(ctx context.Context, name string) error {
		fake, err := server()
		if err != nil {
			return err
		}
		put := func(path, body string) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, fake.url()+path, bytes.NewBufferString(body))
			if err != nil {
				return fmt.Errorf("request: %w", err)
			}
			req.Header.Set("api-key", fake.key)
			resp, err := fake.srv.Client().Do(req)
			if err != nil {
				return fmt.Errorf("PUT %s: %w", path, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("PUT %s: %s", path, resp.Status)
			}
			return nil
		}
		if err := put("/collections/"+name, `{"vectors":{"image":{"size":4,"distance":"Dot"}}}`); err != nil {
			return err
		}
		return put("/collections/"+name+"/points", `{"points":[{"id":1,"vector":{"image":[1,0,0,0]},"payload":{"name":"holiday"}}]}`)
	})
	step(sc, `^the Qdrant server reports the version "([^"]+)"$`, func(version string) error {
		fake, err := server()
		if err != nil {
			return err
		}
		fake.reportVersion(version)
		return nil
	})

	// Outcomes.
	step(sc, `^the connection test reports "([^"]+)"$`, func(want string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if !w.tested {
			return errors.New("no connection test ran")
		}
		if want == "ok" {
			if w.testErr != nil {
				return fmt.Errorf("the test failed: %s", described(w.testErr))
			}
			return nil
		}
		if w.testErr == nil {
			return fmt.Errorf("the test succeeded, want the code %s", want)
		}
		c, ok := errcode.As(w.testErr)
		if !ok || string(c.Code) != want {
			return fmt.Errorf("error %s, want the code %s", described(w.testErr), want)
		}
		return nil
	})
	step(sc, `^the connection test wrote nothing to the Qdrant server$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		fake, err := server()
		if err != nil {
			return err
		}
		for _, r := range fake.since(w.mark) {
			if !qdrantReadRequest(r) {
				return fmt.Errorf("the test wrote to the Qdrant server: %s %s %s", r.method, r.path, r.body)
			}
		}
		return nil
	})
	step(sc, `^the configuration file chooses the local store$`, func(ctx context.Context) error {
		store, err := fileStore(ctx)
		if err != nil {
			return err
		}
		if kind, _ := store["kind"].(string); kind != "" {
			return fmt.Errorf("the file chooses the store %v", store)
		}
		return nil
	})
	step(sc, `^the configuration file chooses the Qdrant store "([^"]+)" with the collection "([^"]+)"$`, func(ctx context.Context, url, collection string) error {
		store, err := fileStore(ctx)
		if err != nil {
			return err
		}
		if store == nil {
			return errors.New("the file has no knowledge.store section")
		}
		if store["kind"] != "qdrant" || store["url"] != url || store["collection"] != collection {
			return fmt.Errorf("knowledge.store is %v, want kind qdrant, url %s, collection %s", store, url, collection)
		}
		return nil
	})
	consent := func(ctx context.Context) (string, error) {
		store, err := fileStore(ctx)
		if err != nil {
			return "", err
		}
		if store == nil {
			return "", errors.New("the file has no knowledge.store section")
		}
		switch at := store["consented_at"].(type) {
		case nil:
			return "", nil
		case string:
			return at, nil
		case time.Time:
			return at.UTC().Format(time.RFC3339), nil
		default:
			return "", fmt.Errorf("knowledge.store.consented_at is %v", at)
		}
	}
	step(sc, `^the configuration file records the consent to the store on "([^"]+)"$`, func(ctx context.Context, at string) error {
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		got, err := consent(ctx)
		if err != nil {
			return err
		}
		t, err := time.Parse(time.RFC3339, got)
		if err != nil || !t.Equal(want) {
			return fmt.Errorf("knowledge.store.consented_at is %q, want %s", got, at)
		}
		return nil
	})
	step(sc, `^the configuration file records no consent to the store$`, func(ctx context.Context) error {
		got, err := consent(ctx)
		if err != nil {
			return err
		}
		if got != "" {
			return fmt.Errorf("knowledge.store.consented_at is %q, want none", got)
		}
		return nil
	})
	step(sc, `^the section reports the Qdrant store "([^"]+)" with the collection "([^"]+)", consented on "([^"]+)"$`, func(ctx context.Context, url, collection, at string) error {
		if _, err := world(); err != nil {
			return err
		}
		v, err := ksv.service.Get(ctx)
		if err != nil {
			return fmt.Errorf("the section: %s", described(err))
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("the section is not JSON: %w", err)
		}
		var view struct {
			Store *struct {
				Kind        string `json:"kind"`
				URL         string `json:"url"`
				Collection  string `json:"collection"`
				ConsentedAt string `json:"consentedAt"`
			} `json:"store"`
		}
		if err := json.Unmarshal(raw, &view); err != nil || view.Store == nil {
			return fmt.Errorf("the section %s has no store", raw)
		}
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		got, err := time.Parse(time.RFC3339, view.Store.ConsentedAt)
		s := view.Store
		if s.Kind != "qdrant" || s.URL != url || s.Collection != collection || err != nil || !got.Equal(want) {
			return fmt.Errorf("the section reports the store %+v, want qdrant %s, collection %s, consented on %s", *s, url, collection, at)
		}
		return nil
	})
	step(sc, `^the Qdrant key in the keychain under "([^"]+)" is "([^"]+)"$`, func(ctx context.Context, ref, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		got, err := w.keychain.Get(ctx, ports.SecretRef(ref))
		if err != nil {
			return fmt.Errorf("the keychain: %w", err)
		}
		if got != key {
			return fmt.Errorf("the keychain holds %q under %s, want %q", got, ref, key)
		}
		return nil
	})
	step(sc, `^the key "([^"]+)" is nowhere in the configuration file$`, func(text string) error {
		if _, err := world(); err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(ksv.dir, "config.yaml"))
		if err != nil {
			return fmt.Errorf("reading the file: %w", err)
		}
		if bytes.Contains(raw, []byte(text)) {
			return fmt.Errorf("the configuration file holds %q:\n%s", text, raw)
		}
		return nil
	})
}
