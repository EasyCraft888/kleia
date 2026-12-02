package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	toolkitwire "github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/domain/scope"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// Toolkit index steps (E45-5, ADR 0084 § Index): the store "kleia_toolkit"
// of the semantic search settings service of the E16-8 steps, and the
// indexer and knowledge.search tool on the index the composition root
// keeps for it (toolkitgrpc.Client.StoreIndex, reopened when the toolkit's
// address or the consent changes, reading the toolkit's settings at each
// call), with the embedder of the E38-14 steps. The client keeps this computer's
// installation id in the scenario's data folder
// (toolkitgrpc.InstallationID). The toolkit is the fake gateway of those
// steps, its Qdrant upstream the fake Qdrant gRPC server of E44-1.

type toolkitIndexWorld struct {
	qdrant *qdrantFake
	path   string // this computer's installation-id file
	id     string // this computer's installation id
	prevID string // the id before Kleia started again
	client *toolkitgrpc.Client
	// keychain holds the toolkit's key, read by every client (E45-2).
	keychain *mutableSecrets
	// keyed is the number of gateway calls received before the gateway
	// required a key.
	keyed int

	other   *toolkitgrpc.Client // another computer
	otherID string

	// index is this computer's index as the composition root keeps it:
	// opened for the toolkit's address and consent (opened), reading the
	// toolkit's current settings at each call.
	index  *toolkitgrpc.Index
	opened toolkitStore

	ix        *knowledge.Indexer
	found     knowledge.Results
	searchErr error
	tested    bool
	testErr   error
	mark      int // the Qdrant requests before the test
	callErr   error
}

var tix *toolkitIndexWorld

// indexMethod is the prefix of the Index service's methods.
const indexMethod = "/kleia.toolkit.v1.Index/"

// storeOrEmbedderCode is the code of a failed pass, as the composition
// root's knowledgeCode reads it: the store's, else the embedder's.
func storeOrEmbedderCode(err error) errcode.Code {
	if c, ok := knowledge.StoreFailure(err); ok {
		return c.Code
	}
	return embedder.Code(err)
}

// indexClient is a client of the scenario's gateways for installation id,
// reading the toolkit's key from keychain (nil: none).
func indexClient(id string, keychain ports.Secrets) *toolkitgrpc.Client {
	return toolkitgrpc.New(toolkitgrpc.Options{Dialer: gatewayDialer, Secrets: keychain, Installation: id})
}

// indexCalls are the Index calls the gateway received.
func indexCalls(g *fakeGateway) []gatewayCall {
	var out []gatewayCall
	for _, c := range g.received() {
		if strings.HasPrefix(c.method, indexMethod) {
			out = append(out, c)
		}
	}
	return out
}

// collectionNames are the collections the fake Qdrant server holds, sorted.
func (f *qdrantFake) collectionNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.collections))
	for n := range f.collections {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// toolkitStore is what the composition root reopens the toolkit's index
// for: the toolkit's address and whether the consent is missing (and the
// client, new when Kleia starts again). A key saved, cleared or rebound
// does not reopen it.
type toolkitStore struct {
	client         *toolkitgrpc.Client
	url            string
	consentMissing bool
}

// indexOf is the toolkit's index of client, as the settings now choose it.
// This computer's index is kept until the toolkit's address or the
// consent changes, as the composition root keeps it (knowledgeEngine.
// remember); the other computer's is opened afresh.
func (w *toolkitIndexWorld) indexOf(client *toolkitgrpc.Client) *toolkitgrpc.Index {
	s := ksv.store.Current()
	current := func() ports.ToolkitSettings { return ksv.store.Current().Toolkit }
	if client != w.client {
		return client.StoreIndex(s, current)
	}
	in := toolkitStore{client: client, url: s.Toolkit.BaseURL(), consentMissing: s.Knowledge.Store.ToolkitConsentMissing(s.Toolkit)}
	if w.index == nil || in != w.opened {
		w.index, w.opened = client.StoreIndex(s, current), in
	}
	return w.index
}

// pass runs a pass of the scenario's sources into the toolkit's index of
// client, as the settings now choose it.
func (w *toolkitIndexWorld) pass(ctx context.Context, client *toolkitgrpc.Client) *knowledge.Indexer {
	ix := knowledge.New(knowledge.Deps{
		Index:     w.indexOf(client),
		Embedder:  tkw.embedderOf,
		Sources:   func() []scope.FileSource { return scope.FileSources(ksv.store.Current().Knowledge) },
		Protected: appdirs.In(filepath.Join(ksv.dir, "Kleia")).Protected(),
		Code:      storeOrEmbedderCode,
	})
	_ = ix.Run(ctx) // a failure is in the progress
	return ix
}

// search runs knowledge.search for query on the toolkit's index of client.
func (w *toolkitIndexWorld) search(ctx context.Context, client *toolkitgrpc.Client, query string) (knowledge.Results, error) {
	search := knowledge.NewSearch(knowledge.SearchDeps{
		Index: w.indexOf(client), Embedder: tkw.embedderOf,
		Scope: func(context.Context) (ports.KnowledgeScope, error) {
			return scope.Active(ksv.store.Current().Knowledge), nil
		},
	})
	args, _ := json.Marshal(map[string]any{"query": query})
	out, err := search.Run(ctx, args)
	if err != nil {
		return knowledge.Results{}, err
	}
	var found knowledge.Results
	if err := json.Unmarshal(out.Data, &found); err != nil {
		return knowledge.Results{}, fmt.Errorf("the results are not JSON: %w", err)
	}
	return found, nil
}

func initToolkitIndex(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		tix = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if tix != nil {
			for _, c := range []*toolkitgrpc.Client{tix.other} {
				if c != nil {
					_ = c.Close()
				}
			}
			_ = tix.qdrant.close()
		}
		return ctx, nil
	})
	world := func() (*toolkitIndexWorld, error) {
		if tix == nil || tkw == nil || ksv == nil {
			return nil, errors.New("no toolkit index: the Background declares it")
		}
		return tix, nil
	}

	step(sc, `^the fake Kleia toolkit hosts an index on a fake Qdrant server$`, func() error {
		if tkw == nil || ksv == nil {
			return errors.New("no toolkit: the Background declares it")
		}
		w := &toolkitIndexWorld{
			qdrant: newQdrantFake(""), path: appdirs.In(filepath.Join(ksv.dir, "Kleia")).Installation,
			keychain: &mutableSecrets{values: map[ports.SecretRef]string{}},
		}
		tix = w
		id, err := toolkitgrpc.InstallationID(w.path)
		if err != nil {
			return fmt.Errorf("the installation id: %w", err)
		}
		w.id, w.client = id, indexClient(id, w.keychain)
		// The embedder goes through the same client, as in the application.
		_ = tkw.client.Close()
		tkw.client = w.client
		tkw.toolkit.index = w.qdrant
		if err := tkw.toolkit.moveTo(tkw.toolkit.addr); err != nil {
			return err
		}
		// The store's connection test, as the composition root's
		// checkStore wires it.
		ksv.deps.CheckStore = func(ctx context.Context) error {
			return w.client.CheckIndex(ctx, ksv.store.Current().Toolkit)
		}
		ksv.service = wails.NewKnowledgeService(ksv.deps)
		return nil
	})
	step(sc, `^the fake Kleia toolkit hosts no index$`, func() error {
		if _, err := world(); err != nil {
			return err
		}
		tkw.toolkit.index = nil
		return tkw.toolkit.moveTo(tkw.toolkit.addr)
	})
	// What the toolkit's Qdrant server answers the gateway.
	step(sc, `^the toolkit's Qdrant server holds a collection of another tool under the name of this computer's index$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.qdrant.createForeign(ctx, "kleia-"+w.id)
	})
	step(sc, `^the toolkit's Qdrant server reports the version "([^"]+)"$`, func(version string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.qdrant.reportVersion(version)
		return nil
	})
	step(sc, `^the toolkit's Qdrant server now requires a key the gateway does not hold$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.qdrant.accept("a-key-of-its-own")
		return nil
	})
	step(sc, `^the toolkit's Qdrant server is stopped$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.qdrant.close()
	})
	step(sc, `^the user (?:chooses|chose) the Kleia toolkit as the semantic index(?: again)?$`, func() error {
		if _, err := world(); err != nil {
			return err
		}
		if _, err := knowledgeCall(ksv.service, "SetStore", map[string]any{"kind": ports.KleiaToolkit}); err != nil {
			return fmt.Errorf("saving the store: %s", described(err))
		}
		return nil
	})
	step(sc, `^the user tests the Kleia toolkit as the semantic index$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mark = w.qdrant.count()
		_, w.testErr = knowledgeCall(ksv.service, "TestStore", ctx, map[string]any{"kind": ports.KleiaToolkit})
		w.tested = true
		return nil
	})
	step(sc, `^Kleia (indexes|indexed) the sources into the toolkit's index$`, func(ctx context.Context, tense string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.ix = w.pass(ctx, w.client)
		if p := w.ix.Progress(); tense == "indexed" && p.Error != "" {
			return fmt.Errorf("the pass failed with %s", p.Error)
		}
		return nil
	})
	step(sc, `^another computer indexes the same sources into the toolkit's index$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.otherID, err = toolkitgrpc.InstallationID(filepath.Join(ksv.dir, "Other", "data", "installation-id")); err != nil {
			return fmt.Errorf("the other installation id: %w", err)
		}
		w.other = indexClient(w.otherID, w.keychain)
		if p := w.pass(ctx, w.other).Progress(); p.Error != "" {
			return fmt.Errorf("the other computer's pass failed with %s", p.Error)
		}
		return nil
	})
	step(sc, `^the file "([^"]+)" of the source "([^"]+)" now reads "([^"]+)"$`, func(file, folder, text string) error {
		if _, err := world(); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(ksv.dir, folder, file), []byte(text), 0o600); err != nil {
			return fmt.Errorf("file: %w", err)
		}
		return nil
	})
	step(sc, `^the model searches the knowledge for "([^"]+)" in the toolkit's index$`, func(ctx context.Context, query string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.found, w.searchErr = w.search(ctx, w.client, query)
		return nil
	})
	step(sc, `^Kleia starts again on the same data folder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		_ = w.client.Close()
		w.prevID = w.id
		if w.id, err = toolkitgrpc.InstallationID(w.path); err != nil {
			return fmt.Errorf("the installation id: %w", err)
		}
		w.client = indexClient(w.id, w.keychain)
		tkw.client = w.client
		return nil
	})
	step(sc, `^the configuration file moves the toolkit to "([^"]+)", where the fake Kleia toolkit now answers$`, func(addr string) error {
		if _, err := world(); err != nil {
			return err
		}
		if err := tkw.toolkit.moveTo(addr); err != nil {
			return err
		}
		s := ksv.store.Current()
		s.Toolkit.URL = tkw.toolkit.url
		return ksv.store.Save(s)
	})
	step(sc, `^the user moves the toolkit to "([^"]+)", consenting$`, func(url string) error {
		if _, err := world(); err != nil {
			return err
		}
		svc := wails.NewToolkitService(wails.ToolkitDeps{Store: ksv.store, Now: func() time.Time { return ksv.e38.now }})
		if err := svc.Set(wails.ToolkitChoiceView{URL: url, Consent: true}); err != nil {
			return fmt.Errorf("moving the toolkit: %s", described(err))
		}
		return nil
	})
	step(sc, `^an Index call reaches the gateway with (no installation id|two installation ids|the installation id "([^"]+)")$`, func(ctx context.Context, what, id string) error {
		w, err := world()
		if err != nil {
			return err
		}
		conn, err := grpc.NewClient("passthrough:///"+tkw.toolkit.addr,
			grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(gatewayDialer))
		if err != nil {
			return fmt.Errorf("connecting: %w", err)
		}
		defer func() { _ = conn.Close() }()
		switch what {
		case "no installation id":
		case "two installation ids":
			ctx = metadata.AppendToOutgoingContext(ctx, "kleia-installation", w.id, "kleia-installation", w.id)
		default:
			ctx = metadata.AppendToOutgoingContext(ctx, "kleia-installation", id)
		}
		_, err = toolkitpb.NewIndexClient(conn).Sources(ctx, &toolkitpb.IndexSourcesRequest{})
		w.callErr = toolkitwire.FromStatus(ctx, ports.CapabilityVectorStore, err)
		return nil
	})

	// Outcomes.
	step(sc, `^the search of the toolkit's index finds "([^"]+)" first, by meaning$`, func(file string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.searchErr != nil {
			return fmt.Errorf("knowledge.search failed: %s", described(w.searchErr))
		}
		if w.found.KeywordOnly || len(w.found.Results) == 0 || filepath.Base(w.found.Results[0].Source) != file {
			return fmt.Errorf("the search found %+v", w.found)
		}
		return nil
	})
	step(sc, `^a search of (this|the other) computer for "([^"]+)" finds no passage reading "([^"]+)"$`, func(ctx context.Context, which, query, text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		client := w.client
		if which == "the other" {
			client = w.other
		}
		found, err := w.search(ctx, client, query)
		if err != nil {
			return fmt.Errorf("knowledge.search failed: %s", described(err))
		}
		if len(found.Results) == 0 {
			return errors.New("the search found nothing, not even the computer's own passages")
		}
		for _, r := range found.Results {
			if r.Text == text {
				return fmt.Errorf("the search found the other computer's passage %q", r.Text)
			}
		}
		return nil
	})
	step(sc, `^the toolkit's index holds (\d+) passages? of the model "([^"]+)"$`, func(ctx context.Context, n int, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.ix != nil {
			if p := w.ix.Progress(); p.Error != "" {
				return fmt.Errorf("the pass failed with %s", p.Error)
			}
		}
		x := w.indexOf(w.client)
		m, err := x.Model(ctx)
		if err != nil {
			return fmt.Errorf("the model: %s", described(err))
		}
		if m.ID != model {
			return fmt.Errorf("the index is of the model %+v, want %s", m, model)
		}
		sources, err := x.Sources(ctx)
		if err != nil {
			return fmt.Errorf("the sources: %s", described(err))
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
	step(sc, `^the configuration file chooses the Kleia toolkit as the semantic index, with no address, collection or key$`, func(ctx context.Context) error {
		if _, err := world(); err != nil {
			return err
		}
		store, err := fileStore(ctx)
		if err != nil {
			return err
		}
		if store["kind"] != ports.KleiaToolkit {
			return fmt.Errorf("knowledge.store is %v", store)
		}
		for _, k := range []string{"url", "collection", "api_key", "api_key_for", "trusted"} {
			if _, ok := store[k]; ok {
				return fmt.Errorf("knowledge.store holds %s: %v", k, store)
			}
		}
		return nil
	})
	step(sc, `^every Index call the gateway received(?: since)? carried this computer's installation id, (without credential|with the key "([^"]+)")$`, func(_, key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		calls := indexCalls(tkw.toolkit)
		if key != "" {
			var since []gatewayCall
			for _, c := range tkw.toolkit.received()[w.keyed:] {
				if strings.HasPrefix(c.method, indexMethod) {
					since = append(since, c)
				}
			}
			calls = since
		}
		if len(calls) == 0 {
			return errors.New("the gateway received no Index call")
		}
		for _, c := range calls {
			if got := c.md.Get("kleia-installation"); len(got) != 1 || got[0] != w.id {
				return fmt.Errorf("%s carried the installation ids %q, want %q", c.method, got, w.id)
			}
			if key != "" {
				if auth := c.md.Get("authorization"); len(auth) != 1 || auth[0] != "Bearer "+key {
					return fmt.Errorf("%s carried the authorization %q", c.method, auth)
				}
			}
		}
		if key != "" {
			return nil
		}
		return withoutCredential(calls)
	})
	step(sc, `^the toolkit's gateway now requires the key "([^"]+)", saved for its address$`, func(key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.keyed = len(tkw.toolkit.received())
		tkw.toolkit.key = key
		if err := tkw.toolkit.moveTo(tkw.toolkit.addr); err != nil {
			return err
		}
		ref := ports.ToolkitKeyRef(tkw.toolkit.url)
		w.keychain.set(ref, key)
		s := ksv.store.Current()
		s.Toolkit.APIKey, s.Toolkit.APIKeyFor = ref, tkw.toolkit.url
		return ksv.store.Save(s)
	})
	step(sc, `^the gateway received 1 call of "([^"]+)", and no other Index call$`, func(method string) error {
		if _, err := world(); err != nil {
			return err
		}
		calls := indexCalls(tkw.toolkit)
		if len(calls) != 1 || methodName(calls[0].method) != method {
			return fmt.Errorf("the gateway received the Index calls %+v", calls)
		}
		return nil
	})
	step(sc, `^the gateway received no Index call$`, func() error {
		if _, err := world(); err != nil {
			return err
		}
		if calls := indexCalls(tkw.toolkit); len(calls) != 0 {
			return fmt.Errorf("the gateway received the Index calls %+v", calls)
		}
		return nil
	})
	step(sc, `^the fake Qdrant server holds 1 collection, named after this computer's installation id$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if names := w.qdrant.collectionNames(); !slices.Equal(names, []string{"kleia-" + w.id}) {
			return fmt.Errorf("the fake Qdrant server holds the collections %q, want kleia-%s", names, w.id)
		}
		return nil
	})
	step(sc, `^the fake Qdrant server holds 2 collections, one per computer$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		want := []string{"kleia-" + w.id, "kleia-" + w.otherID}
		slices.Sort(want)
		if names := w.qdrant.collectionNames(); w.id == w.otherID || !slices.Equal(names, want) {
			return fmt.Errorf("the fake Qdrant server holds the collections %q, want %q", names, want)
		}
		return nil
	})
	step(sc, `^every passage the fake Qdrant server holds has a dense vector of (\d+) values and a BM25 vector$`, func(dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		passages := 0
		for _, name := range w.qdrant.collectionNames() {
			for _, p := range w.qdrant.collection(name).points {
				if p.payload["type"] != "chunk" {
					continue
				}
				passages++
				if len(p.dense["dense"]) != dims || len(p.sparse["bm25"].Indices) == 0 {
					return fmt.Errorf("the passage %s holds the dense vector %v and the BM25 vector %+v", p.id, p.dense, p.sparse)
				}
			}
		}
		if passages == 0 {
			return errors.New("the fake Qdrant server holds no passage")
		}
		return nil
	})
	step(sc, `^the data folder holds the same installation id as before$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(w.path)
		if err != nil {
			return fmt.Errorf("reading the id: %w", err)
		}
		if got := strings.TrimSpace(string(raw)); w.prevID == "" || got != w.prevID || w.id != w.prevID {
			return fmt.Errorf("the id is %q (in use %q), want %q", got, w.id, w.prevID)
		}
		return nil
	})
	step(sc, `^the index test succeeds$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !w.tested || w.testErr != nil {
			return fmt.Errorf("the test ran %v: %s", w.tested, described(w.testErr))
		}
		return nil
	})
	step(sc, `^the index test fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if c, ok := errcode.As(w.testErr); !w.tested || !ok || string(c.Code) != code {
			return fmt.Errorf("the test answered %s, want the code %s", described(w.testErr), code)
		}
		return nil
	})
	step(sc, `^the fake Qdrant server was only read$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		reqs := w.qdrant.since(w.mark)
		if len(reqs) == 0 {
			return errors.New("the fake Qdrant server received no request")
		}
		for _, r := range reqs {
			if !qdrantReads[r.method] {
				return fmt.Errorf("the test wrote to the Qdrant server: %s", r.method)
			}
		}
		return nil
	})
	step(sc, `^the index test wrote nothing to the fake Qdrant server$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, request := range w.qdrant.since(w.mark) {
			if !qdrantReads[request.method] {
				return fmt.Errorf("the test wrote to the Qdrant server: %s", request.method)
			}
		}
		return nil
	})
	step(sc, `^the fake Qdrant server received no request$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if n := w.qdrant.count(); n != 0 {
			return fmt.Errorf("the fake Qdrant server received %d requests: %+v", n, w.qdrant.since(0))
		}
		return nil
	})
	step(sc, `^the indexing pass of the toolkit's index fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.ix == nil {
			return errors.New("no pass ran")
		}
		if p := w.ix.Progress(); p.State != knowledge.Failed || string(p.Error) != code {
			return fmt.Errorf("the pass ended %+v, want failed with %s", p, code)
		}
		return nil
	})
	step(sc, `^the Index call fails with the code "([^"]+)"$`, func(code string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if c, ok := errcode.As(w.callErr); !ok || string(c.Code) != code {
			return fmt.Errorf("the call answered %s, want the code %s", described(w.callErr), code)
		}
		return nil
	})
}
