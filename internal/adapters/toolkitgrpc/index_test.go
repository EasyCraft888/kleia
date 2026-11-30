package toolkitgrpc_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
)

const installation = "6f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b"

// memIndex keeps the last upsert; its other calls answer nothing.
type memIndex struct {
	mu         sync.Mutex
	collection string
	src        ports.KnowledgeSource
	chunks     []ports.KnowledgeChunk
	upserts    int
	sources    []ports.KnowledgeSource // what Sources answers
}

func (m *memIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) { return false, nil }
func (m *memIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{}, nil
}

func (m *memIndex) Upsert(_ context.Context, src ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.src, m.chunks = src, chunks
	m.upserts++
	return nil
}

func (m *memIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return nil, nil
}
func (m *memIndex) Forget(context.Context, ports.KnowledgeRef) error { return nil }
func (m *memIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return m.sources, nil
}
func (m *memIndex) Check(context.Context) error { return nil }

func withIndex(t *testing.T, id string) (*toolkitgrpc.Client, ports.ToolkitSettings, *memIndex) {
	t.Helper()
	x := &memIndex{}
	g := &gateways{}
	g.start(t, "127.0.0.1:8765", gateway.Upstreams{Index: func(c string) (gateway.Index, error) {
		x.collection = c
		return x, nil
	}})
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial, Installation: id})
	t.Cleanup(func() { _ = c.Close() })
	return c, ports.ToolkitSettings{}, x
}

func storeCode(t *testing.T, what string, err error, want errcode.Code) {
	t.Helper()
	if c, ok := knowledge.StoreFailure(err); !ok || c.Code != want {
		t.Errorf("%s: %v, want %s", what, err, want)
	}
}

func TestAnUpsertLargerThanAMessageGoesInBatches(t *testing.T) {
	c, ts, x := withIndex(t, installation)
	text := strings.Repeat("x", toolkitgrpc.MaxUpsertBatch/3)
	var chunks []ports.KnowledgeChunk
	for range 7 {
		chunks = append(chunks, ports.KnowledgeChunk{Text: text, Vector: []float32{1, 2}})
	}
	src := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f"}
	if err := c.Index(ts).Upsert(context.Background(), src, chunks); err != nil {
		t.Fatal(err)
	}
	if x.upserts != 1 || len(x.chunks) != 7 || x.src.KnowledgeRef != src.KnowledgeRef || x.collection != "kleia-"+installation {
		t.Errorf("written %d times: %d chunks of %+v in %s", x.upserts, len(x.chunks), x.src, x.collection)
	}
	if n := len(toolkitgrpc.ChunkBatches(chunks)); n < 3 {
		t.Errorf("%d batches", n)
	}
	if toolkitgrpc.ChunkBatches(nil) != nil {
		t.Error("batches of nothing")
	}
	if err := c.Index(ts).Upsert(context.Background(), src, nil); err != nil || len(x.chunks) != 0 {
		t.Errorf("an empty source: %v, %d chunks", err, len(x.chunks))
	}
}

func TestAChunkLargerThanABatchGoesAlone(t *testing.T) {
	big := ports.KnowledgeChunk{Text: strings.Repeat("y", toolkitgrpc.MaxUpsertBatch)}
	small := ports.KnowledgeChunk{Text: "z"}
	if got := toolkitgrpc.ChunkBatches([]ports.KnowledgeChunk{small, big, small}); len(got) != 3 || len(got[1].GetChunks()) != 1 {
		t.Errorf("%d batches", len(got))
	}
}

func TestTheIndexFailsWithoutAnInstallationIDSendingNothing(t *testing.T) {
	c, ts, x := withIndex(t, "")
	_, err := c.Index(ts).Sources(context.Background())
	storeCode(t, "sources", err, errcode.KnowledgeStoreUnreachable)
	if x.collection != "" {
		t.Error("the gateway was called")
	}
}

func TestTheToolkitIndexNeedsTheConsentWhenItLeavesTheMachine(t *testing.T) {
	c, _, x := withIndex(t, installation)
	var s ports.Settings
	s.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	s.Knowledge.Store.Provider = ports.KleiaToolkit
	idx := c.StoreIndex(s, func() ports.ToolkitSettings { return s.Toolkit })
	ctx := context.Background()
	_, err := idx.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 4})
	storeCode(t, "set model", err, errcode.KnowledgeStoreConsentRequired)
	_, err = idx.Model(ctx)
	storeCode(t, "model", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "upsert", idx.Upsert(ctx, ports.KnowledgeSource{}, nil), errcode.KnowledgeStoreConsentRequired)
	_, err = idx.Search(ctx, ports.KnowledgeQuery{})
	storeCode(t, "search", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "forget", idx.Forget(ctx, ports.KnowledgeRef{}), errcode.KnowledgeStoreConsentRequired)
	_, err = idx.Sources(ctx)
	storeCode(t, "sources", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "check", idx.Check(ctx), errcode.KnowledgeStoreConsentRequired)
	if x.collection != "" {
		t.Error("the gateway was called")
	}
	// The consent given, the call goes on to the gateway, which is not at
	// that address here.
	s.Knowledge.Store.ConsentedAt = time.Unix(1, 0)
	_, err = c.StoreIndex(s, func() ports.ToolkitSettings { return s.Toolkit }).Sources(ctx)
	storeCode(t, "consented", err, errcode.KnowledgeStoreUnreachable)
}

// The gateway sends up to 64 MiB (ADR 0084 § Transport): a list of
// sources over gRPC's default 4 MiB is received whole.
func TestSourcesOverFourMiBAreReceived(t *testing.T) {
	c, ts, x := withIndex(t, installation)
	ref := strings.Repeat("r", 1<<10)
	for i := range 6 << 10 { // 6 MiB of references
		x.sources = append(x.sources, ports.KnowledgeSource{
			KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: fmt.Sprintf("/%d/%s", i, ref)}, Fingerprint: "f",
		})
	}
	got, err := c.Index(ts).Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(x.sources) {
		t.Errorf("%d sources, want %d", len(got), len(x.sources))
	}
}

// A store index reads the toolkit's settings at each call: a key saved
// after it was opened goes with its next call, with no new index.
func TestTheStoreIndexReadsTheToolkitsCurrentKey(t *testing.T) {
	x := &memIndex{}
	g := &gateways{lis: map[string]*bufconn.Listener{}}
	lis := bufconn.Listen(1 << 20)
	srv := server.New(gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Index: func(string) (gateway.Index, error) {
		return x, nil
	}}, Version: "v-test"}), gateway.SingleKey(gatewayKey))
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	g.lis["127.0.0.1:8765"] = lis
	v := &vault{}
	v.set(gatewayKey)
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial, Secrets: v, Installation: installation})
	t.Cleanup(func() { _ = c.Close() })
	var (
		mu sync.Mutex
		s  ports.Settings
	)
	s.Knowledge.Store.Provider = ports.KleiaToolkit
	idx := c.StoreIndex(s, func() ports.ToolkitSettings {
		mu.Lock()
		defer mu.Unlock()
		return s.Toolkit
	})
	ctx := context.Background()
	if _, err := idx.Sources(ctx); err == nil {
		t.Fatal("the gateway answered a call with no key")
	}
	mu.Lock()
	s.Toolkit = saved
	mu.Unlock()
	if _, err := idx.Sources(ctx); err != nil {
		t.Errorf("with the key saved since: %v", err)
	}
}

func TestTheIndexCallsReachThisInstallationsIndex(t *testing.T) {
	c, ts, x := withIndex(t, installation)
	idx := c.Index(ts)
	bg := context.Background()
	if _, err := idx.SetModel(bg, ports.EmbeddingModel{ID: "m", Dimensions: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Model(bg); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Search(bg, ports.KnowledgeQuery{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Forget(bg, ports.KnowledgeRef{Kind: "file", Ref: "/a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := idx.Sources(bg); err != nil {
		t.Fatal(err)
	}
	if err := c.CheckIndex(bg, ts); err != nil {
		t.Fatal(err)
	}
	if x.collection != "kleia-"+installation {
		t.Errorf("collection %q", x.collection)
	}
}

func TestAnUnreachableGatewayIsTheStoresFailure(t *testing.T) {
	c, _, _ := withIndex(t, installation)
	ctx := context.Background()
	for name, ts := range map[string]ports.ToolkitSettings{
		"no gateway there": {URL: "http://127.0.0.1:9999"},
		"a bad address":    {URL: "ftp://toolkit"},
	} {
		idx := c.Index(ts)
		_, err := idx.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 4})
		storeCode(t, name+" set model", err, errcode.KnowledgeStoreUnreachable)
		_, err = idx.Model(ctx)
		storeCode(t, name+" model", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" upsert", idx.Upsert(ctx, ports.KnowledgeSource{}, nil), errcode.KnowledgeStoreUnreachable)
		_, err = idx.Search(ctx, ports.KnowledgeQuery{})
		storeCode(t, name+" search", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" forget", idx.Forget(ctx, ports.KnowledgeRef{}), errcode.KnowledgeStoreUnreachable)
		_, err = idx.Sources(ctx)
		storeCode(t, name+" sources", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" check", idx.Check(ctx), errcode.KnowledgeStoreUnreachable)
	}
}

// The toolkit's key on the Index calls (E45-2): a key that cannot be sent
// is the store's key failure, never a call.
func TestAnIndexKeyThatCannotBeSentIsTheStoresKeyFailure(t *testing.T) {
	v := &vault{}
	g := &gateways{}
	x := &memIndex{}
	g.start(t, "192.168.1.20:8765", gateway.Upstreams{Index: func(c string) (gateway.Index, error) {
		x.collection = c
		return x, nil
	}})
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial, Secrets: v, Installation: installation})
	t.Cleanup(func() { _ = c.Close() })
	for code, ts := range map[errcode.Code]ports.ToolkitSettings{
		errcode.SettingsInsecureTransport:  {URL: "http://192.168.1.20:8765", APIKey: ports.ToolkitKeyRef("http://192.168.1.20:8765"), APIKeyFor: "http://192.168.1.20:8765"},
		errcode.SettingsProviderKeyMissing: {URL: "https://192.168.1.20:8765", APIKey: ports.ToolkitKeyRef("https://192.168.1.20:8765"), APIKeyFor: "https://192.168.1.20:8765"},
	} {
		_, err := c.Index(ts).Sources(context.Background())
		storeCode(t, string(code), err, code)
		if !errors.Is(err, ports.ErrKnowledgeStoreKey) {
			t.Errorf("%s: %v is not the store's key failure", code, err)
		}
	}
	if x.collection != "" {
		t.Error("the gateway was called")
	}
}
