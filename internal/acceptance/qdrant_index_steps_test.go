package acceptance_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cucumber/godog"
	pb "github.com/qdrant/go-client/qdrant"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Qdrant knowledge index steps (E38-11): the Qdrant index, reached through
// the seam of qdrant_seam_test.go, on the fake Qdrant server of
// qdrant_fake_test.go, with its key in an in-memory keychain. The index's
// world is the one of the E16-2 steps (kix): the contract steps act on it
// whatever the store.

// qdrantKeyRef is the keychain reference of the Qdrant key.
const qdrantKeyRef = ports.SecretRef("provider/qdrant")

// qdrantNow is the clock of the Qdrant scenarios.
var qdrantNow = time.Date(2026, time.November, 26, 9, 0, 0, 0, time.UTC)

// contractFeatures are the shared contract of every knowledge index.
var contractFeatures = []string{"../../features/knowledge/index.feature", "../../features/knowledge/filtered-index.feature"}

// qdrantScenario is the Qdrant server of a scenario and the keychain that
// holds its key.
type qdrantScenario struct {
	fake    *qdrantFake
	secrets *mutableSecrets
	// realURL is the address of a real Qdrant server (@network).
	realURL string
	// contract is the outcome of the contract run against it.
	contract       int
	contractOutput bytes.Buffer
}

var qdw *qdrantScenario

// openQdrantWorld opens the Qdrant index of rig as the world's index.
func openQdrantWorld(w *knowledgeIndexWorld, rig qdrantRig) error {
	w.qdrantRig = rig
	idx, err := openQdrantIndex(rig)
	if err != nil {
		return fmt.Errorf("opening the Qdrant index: %w", err)
	}
	w.index = idx
	if c, ok := idx.(io.Closer); ok {
		w.closers = append(w.closers, c.Close)
	}
	return nil
}

// qdrantFakeStore is a Qdrant index on a fake server of its own, with a
// key: the store of the contract run on Qdrant.
func qdrantFakeStore(_ context.Context, w *knowledgeIndexWorld) error {
	const key = "contract-key"
	fake := newQdrantFake(key)
	w.closers = append(w.closers, fake.close)
	w.qdrant = fake
	return openQdrantWorld(w, qdrantRig{
		url: fake.url(), apiKey: qdrantKeyRef, dial: fake.dialOptions(),
		secrets: &mutableSecrets{values: map[ports.SecretRef]string{qdrantKeyRef: key}},
		now:     func() time.Time { return qdrantNow },
	})
}

// qdrantRealStore is a Qdrant index on the real server at url, in a
// collection of its own, deleted when the scenario ends.
func qdrantRealStore(url, key string) knowledgeStore {
	return func(ctx context.Context, w *knowledgeIndexWorld) error {
		suffix := make([]byte, 6)
		_, _ = rand.Read(suffix)
		collection := "kleia-contract-" + hex.EncodeToString(suffix)
		rig := qdrantRig{url: url, collection: collection, now: func() time.Time { return qdrantNow }}
		if key != "" {
			rig.apiKey = qdrantKeyRef
			rig.secrets = &mutableSecrets{values: map[ports.SecretRef]string{qdrantKeyRef: key}}
		}
		w.closers = append(w.closers, func() error { return dropRealCollection(context.WithoutCancel(ctx), url, key, collection) })
		return openQdrantWorld(w, rig)
	}
}

// runKnowledgeContract runs the scenarios of index.feature on store and
// returns godog's status.
func runKnowledgeContract(t *testing.T, store knowledgeStore, out io.Writer) int {
	o := godog.Options{
		Paths:    contractFeatures,
		Tags:     "@E16-2,@E23-2,@E23-4 && ~@wip",
		Dialect:  "en",
		Strict:   true,
		Format:   "progress",
		Output:   out,
		TestingT: t,
	}
	suite := godog.TestSuite{
		Name:                "knowledge-index-contract",
		ScenarioInitializer: func(sc *godog.ScenarioContext) { initKnowledgeIndexOn(sc, store) },
		Options:             &o,
	}
	return suite.Run()
}

// TestKnowledgeIndexContractOnQdrant runs the E16-2 contract of the
// knowledge index on the Qdrant index, against the fake Qdrant server: the
// same scenarios as on the SQLite index (E38-11).
func TestKnowledgeIndexContractOnQdrant(t *testing.T) {
	if status := runKnowledgeContract(t, qdrantFakeStore, os.Stdout); status != 0 {
		t.Fatalf("the knowledge index contract fails on Qdrant (status %d)", status)
	}
}

func initQdrantIndex(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		qdw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if qdw != nil && qdw.fake != nil {
			_ = qdw.fake.close()
		}
		qdw = nil
		return ctx, nil
	})
	server := func() (*qdrantScenario, error) {
		if qdw == nil || qdw.fake == nil {
			return nil, errors.New("no Qdrant server: the Background starts it")
		}
		return qdw, nil
	}
	world := func() (*knowledgeIndexWorld, error) {
		if kix == nil || kix.qdrant == nil {
			return nil, errors.New("no knowledge index on Qdrant: the Background opens it")
		}
		return kix, nil
	}

	step(sc, `^a Qdrant server that accepts the key "([^"]+)"$`, func(key string) {
		qdw = &qdrantScenario{fake: newQdrantFake(key), secrets: &mutableSecrets{values: map[ports.SecretRef]string{}}}
	})
	step(sc, `^the keychain (?:now )?holds "([^"]+)" as the Qdrant key$`, func(key string) error {
		s, err := server()
		if err != nil {
			return err
		}
		s.secrets.set(qdrantKeyRef, key)
		return nil
	})
	step(sc, `^an empty knowledge index on that Qdrant server for the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		s, err := server()
		if err != nil {
			return err
		}
		return openKnowledgeWorld(ctx, func(_ context.Context, w *knowledgeIndexWorld) error {
			w.qdrant = s.fake
			return openQdrantWorld(w, qdrantRig{
				url: s.fake.url(), apiKey: qdrantKeyRef, secrets: s.secrets, dial: s.fake.dialOptions(),
				now: func() time.Time { return qdrantNow },
			})
		}, ports.EmbeddingModel{ID: id, Dimensions: dims})
	})
	step(sc, `^the Qdrant server now accepts only the key "([^"]+)"$`, func(key string) error {
		s, err := server()
		if err != nil {
			return err
		}
		s.fake.accept(key)
		return nil
	})

	// The failures of the server.
	step(sc, `^the Qdrant server is stopped$`, func() error {
		s, err := server()
		if err != nil {
			return err
		}
		return s.fake.close()
	})
	step(sc, `^the Qdrant server answers (\d{3}) to every request$`, func(status int) error {
		s, err := server()
		if err != nil {
			return err
		}
		s.fake.answer(status)
		return nil
	})
	step(sc, `^the Qdrant server answers something other than JSON$`, func() error {
		s, err := server()
		if err != nil {
			return err
		}
		s.fake.answerGarbage()
		return nil
	})
	step(sc, `^the Qdrant server no longer accepts the key in the keychain$`, func() error {
		s, err := server()
		if err != nil {
			return err
		}
		s.fake.accept("rotated-key")
		return nil
	})
	step(sc, `^the Qdrant key in the keychain may only read$`, func() error {
		s, err := server()
		if err != nil {
			return err
		}
		key, err := s.secrets.Get(context.Background(), qdrantKeyRef)
		if err != nil {
			return err
		}
		s.fake.accept("admin-key")
		s.fake.acceptReadOnly(key)
		return nil
	})
	step(sc, `^the keychain no longer holds the Qdrant key$`, func() error {
		s, err := server()
		if err != nil {
			return err
		}
		s.secrets.remove(qdrantKeyRef)
		return nil
	})

	// Actions.
	step(sc, `^the file "([^"]+)" is sent to the index with the chunk "([^"]+)"$`, func(ctx context.Context, path, text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		w.err = w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeFile, Ref: path}, Fingerprint: "fp"},
			[]ports.KnowledgeChunk{{Text: text, Vector: embeddertest.Vector(text, w.model.Dimensions)}})
		return nil
	})
	step(sc, `^Kleia opens the index again on the same Qdrant server for the model "([^"]+)" with (\d+) dimensions$`, func(ctx context.Context, id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.begin()
		if err := openQdrantWorld(w, w.qdrantRig); err != nil {
			return err
		}
		w.model = ports.EmbeddingModel{ID: id, Dimensions: dims}
		w.rebuild, w.err = w.index.SetModel(ctx, w.model)
		return w.err
	})

	// Outcomes.
	step(sc, `^the search reached the Qdrant server in one query fusing by RRF the dense vectors and the BM25 vectors$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return checkHybridQuery(w)
	})
	step(sc, `^no request to the Qdrant server holds the words (.+)$`, func(list string) error {
		w, err := world()
		if err != nil {
			return err
		}
		words := quotedList(list)
		if len(words) == 0 {
			return fmt.Errorf("no word in %s", list)
		}
		// Only the search's requests: indexing sends the chunks' text and
		// refs, which the index must store to return them.
		for _, r := range w.qdrant.since(w.mark) {
			seen := strings.ToLower(r.method + " " + string(r.body))
			for _, word := range words {
				if strings.Contains(seen, strings.ToLower(word)) {
					return fmt.Errorf("the request %s holds %q: %s", r.method, word, r.body)
				}
			}
		}
		return nil
	})
	step(sc, `^every request of the search carried the key "([^"]+)" in its api-key header$`, func(key string) error {
		w, err := world()
		if err != nil {
			return err
		}
		reqs := w.qdrant.since(w.mark)
		if len(reqs) == 0 {
			return errors.New("the search sent no request to the Qdrant server")
		}
		for _, r := range reqs {
			if r.apiKey != key {
				return fmt.Errorf("the request %s carried the api-key %q, want %q", r.method, r.apiKey, key)
			}
		}
		return nil
	})
	step(sc, `^no request to the Qdrant server holds a key in its address or its body$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, r := range w.qdrant.since(0) {
			for _, key := range []string{"first-key", "second-key"} {
				if strings.Contains(r.method, key) || bytes.Contains(r.body, []byte(key)) {
					return fmt.Errorf("the request %s holds the key %q", r.method, key)
				}
			}
		}
		return nil
	})
	step(sc, `^the Qdrant collection "([^"]+)" holds dense vectors of (\d+) dimensions compared by cosine and sparse vectors weighted by IDF$`, func(name string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		c := w.qdrant.collection(name)
		if c == nil {
			return fmt.Errorf("no collection %q on the Qdrant server", name)
		}
		if len(c.dense) != 1 {
			return fmt.Errorf("the collection has the dense vectors %+v, want one", c.dense)
		}
		for n, p := range c.dense {
			if p.Size != dims || p.Distance != "Cosine" {
				return fmt.Errorf("the dense vector %q is %+v, want %d dimensions by Cosine", n, p, dims)
			}
		}
		if len(c.sparse) != 1 {
			return fmt.Errorf("the collection has the sparse vectors %+v, want one", c.sparse)
		}
		for n, mod := range c.sparse {
			if mod != "idf" {
				return fmt.Errorf("the sparse vector %q has the modifier %q, want idf", n, mod)
			}
		}
		return nil
	})
	step(sc, `^the Qdrant collection "([^"]+)" holds only the record of the model "([^"]+)" with (\d+) dimensions$`, func(name, id string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		c := w.qdrant.collection(name)
		if c == nil {
			return fmt.Errorf("no collection %q on the Qdrant server", name)
		}
		if len(c.points) != 1 {
			var payloads []map[string]any
			for _, p := range c.points {
				payloads = append(payloads, p.payload)
			}
			return fmt.Errorf("the collection holds %d points, want the model's only: %v", len(c.points), payloads)
		}
		for _, p := range c.points {
			if fmt.Sprint(p.payload["model"]) != id || fmt.Sprint(p.payload["dimensions"]) != fmt.Sprint(dims) {
				return fmt.Errorf("the collection records %v, want the model %s with %d dimensions", p.payload, id, dims)
			}
			if len(p.dense) != 0 || len(p.sparse) != 0 {
				return errors.New("the model's record holds a vector")
			}
		}
		return nil
	})
	step(sc, `^indexing fails with "([^"]+)"$`, func(want string) error {
		w, err := world()
		if err != nil {
			return err
		}
		fields := strings.Fields(want)
		c, ok := errcode.As(w.err)
		if !ok || string(c.Code) != fields[0] {
			return fmt.Errorf("error %w, want the code %s", w.err, fields[0])
		}
		for _, kv := range fields[1:] {
			k, v, _ := strings.Cut(kv, "=")
			if c.Params[k] != v {
				return fmt.Errorf("error %w, want %s", w.err, want)
			}
		}
		return nil
	})
	step(sc, `^nothing is written in the data folder$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(w.dir)
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return fmt.Errorf("the data folder holds %v", names)
		}
		return nil
	})

	// The contract against a real server (@network).
	step(sc, `^the real Qdrant server of KLEIA_QDRANT_URL$`, func() error {
		url := os.Getenv("KLEIA_QDRANT_URL")
		if url == "" {
			return errors.New("KLEIA_QDRANT_URL is not set: give the address of a Qdrant server")
		}
		qdw = &qdrantScenario{realURL: url}
		return nil
	})
	step(sc, `^the scenarios of index\.feature are run against it$`, func() error {
		if qdw == nil || qdw.realURL == "" {
			return errors.New("no real Qdrant server")
		}
		qdw.contract = runKnowledgeContract(nil, qdrantRealStore(qdw.realURL, os.Getenv("KLEIA_QDRANT_API_KEY")), &qdw.contractOutput)
		return nil
	})
	step(sc, `^every scenario of index\.feature passes$`, func() error {
		if qdw == nil || qdw.realURL == "" {
			return errors.New("no real Qdrant server")
		}
		if qdw.contract != 0 {
			return fmt.Errorf("the contract fails against %s:\n%s", qdw.realURL, qdw.contractOutput.String())
		}
		return nil
	})
}

// checkHybridQuery checks that the world's last action sent one request,
// a Query of the Query API fusing by RRF a prefetch on the collection's
// dense vectors and one on its sparse vectors.
func checkHybridQuery(w *knowledgeIndexWorld) error {
	if w.err != nil {
		return fmt.Errorf("search failed: %w", w.err)
	}
	reqs := w.qdrant.since(w.mark)
	if len(reqs) != 1 {
		var sent []string
		for _, r := range reqs {
			sent = append(sent, r.method)
		}
		return fmt.Errorf("the search sent %d requests, want one query: %v", len(reqs), sent)
	}
	r := reqs[0]
	q, ok := r.msg.(*pb.QueryPoints)
	if r.method != "/qdrant.Points/Query" || !ok {
		return fmt.Errorf("the search sent %s, not a query of the Query API", r.method)
	}
	switch v := q.GetQuery().GetVariant().(type) {
	case *pb.Query_Rrf:
	case *pb.Query_Fusion:
		if v.Fusion != pb.Fusion_RRF {
			return fmt.Errorf("the query %s does not fuse by RRF", r.body)
		}
	default:
		return fmt.Errorf("the query %s does not fuse by RRF", r.body)
	}
	c := w.qdrant.collection(q.GetCollectionName())
	if c == nil {
		return fmt.Errorf("the query %s names no collection of the server", r.body)
	}
	var dense, sparse int
	for _, p := range q.GetPrefetch() {
		near := p.GetQuery().GetNearest()
		if _, ok := c.dense[p.GetUsing()]; ok && len(near.GetDense().GetData()) > 0 {
			dense++
		}
		if _, ok := c.sparse[p.GetUsing()]; ok && len(near.GetSparse().GetIndices()) > 0 {
			sparse++
		}
	}
	if len(q.GetPrefetch()) != 2 || dense != 1 || sparse != 1 {
		return fmt.Errorf("the query %s does not prefetch once the dense vectors and once the sparse vectors", r.body)
	}
	return nil
}

// dropRealCollection deletes the collection of a contract run on the real
// server at url.
func dropRealCollection(ctx context.Context, url, key, collection string) error {
	u, err := neturl.Parse(url)
	if err != nil {
		return fmt.Errorf("the address %s: %w", url, err)
	}
	port, err := strconv.Atoi(cmp.Or(u.Port(), "6334"))
	if err != nil {
		return fmt.Errorf("the port of %s: %w", url, err)
	}
	client, err := pb.NewClient(&pb.Config{Host: u.Hostname(), Port: port, APIKey: key, UseTLS: u.Scheme == "https", SkipCompatibilityCheck: true})
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", url, err)
	}
	defer func() { _ = client.Close() }()
	if err := client.DeleteCollection(ctx, collection); err != nil {
		return fmt.Errorf("deleting %s: %w", collection, err)
	}
	return nil
}
