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

// memoryIndex keeps the last upsert; its other calls answer nothing.
type memoryIndex struct {
	mu         sync.Mutex
	collection string
	source     ports.KnowledgeSource
	chunks     []ports.KnowledgeChunk
	upserts    int
	sources    []ports.KnowledgeSource // what Sources answers
}

func (fake *memoryIndex) SetModel(context.Context, ports.EmbeddingModel) (bool, error) {
	return false, nil
}
func (fake *memoryIndex) Model(context.Context) (ports.EmbeddingModel, error) {
	return ports.EmbeddingModel{}, nil
}

func (fake *memoryIndex) Upsert(_ context.Context, source ports.KnowledgeSource, chunks []ports.KnowledgeChunk) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.source, fake.chunks = source, chunks
	fake.upserts++
	return nil
}

func (fake *memoryIndex) Search(context.Context, ports.KnowledgeQuery) ([]ports.KnowledgeHit, error) {
	return nil, nil
}
func (fake *memoryIndex) Forget(context.Context, ports.KnowledgeRef) error { return nil }
func (fake *memoryIndex) Sources(context.Context) ([]ports.KnowledgeSource, error) {
	return fake.sources, nil
}
func (fake *memoryIndex) Check(context.Context) error { return nil }

func withIndex(t *testing.T, id string) (*toolkitgrpc.Client, ports.ToolkitSettings, *memoryIndex) {
	t.Helper()
	memory := &memoryIndex{}
	servers := &gateways{}
	servers.start(t, "127.0.0.1:8765", gateway.Upstreams{Index: func(caller string) (gateway.Index, error) {
		memory.collection = caller
		return memory, nil
	}})
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial, Installation: id})
	t.Cleanup(func() { _ = client.Close() })
	return client, ports.ToolkitSettings{}, memory
}

func storeCode(t *testing.T, what string, err error, want errcode.Code) {
	t.Helper()
	if coded, ok := knowledge.StoreFailure(err); !ok || coded.Code != want {
		t.Errorf("%s: %v, want %s", what, err, want)
	}
}

func TestAnUpsertLargerThanAMessageGoesInBatches(t *testing.T) {
	client, toolkit, memory := withIndex(t, installation)
	text := strings.Repeat("x", toolkitgrpc.MaxUpsertBatch/3)
	var chunks []ports.KnowledgeChunk
	for range 7 {
		chunks = append(chunks, ports.KnowledgeChunk{Text: text, Vector: []float32{1, 2}})
	}
	source := ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: "/a"}, Fingerprint: "f"}
	if err := client.Index(toolkit).Upsert(context.Background(), source, chunks); err != nil {
		t.Fatal(err)
	}
	if memory.upserts != 1 || len(memory.chunks) != 7 || memory.source.KnowledgeRef != source.KnowledgeRef || memory.collection != "kleia-"+installation {
		t.Errorf("written %d times: %d chunks of %+v in %s", memory.upserts, len(memory.chunks), memory.source, memory.collection)
	}
	if batches := len(toolkitgrpc.ChunkBatches(chunks)); batches < 3 {
		t.Errorf("%d batches", batches)
	}
	if toolkitgrpc.ChunkBatches(nil) != nil {
		t.Error("batches of nothing")
	}
	if err := client.Index(toolkit).Upsert(context.Background(), source, nil); err != nil || len(memory.chunks) != 0 {
		t.Errorf("an empty source: %v, %d chunks", err, len(memory.chunks))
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
	client, toolkit, memory := withIndex(t, "")
	_, err := client.Index(toolkit).Sources(context.Background())
	storeCode(t, "sources", err, errcode.KnowledgeStoreUnreachable)
	if memory.collection != "" {
		t.Error("the gateway was called")
	}
}

func TestTheToolkitIndexNeedsTheConsentWhenItLeavesTheMachine(t *testing.T) {
	client, _, memory := withIndex(t, installation)
	var settings ports.Settings
	settings.Toolkit = ports.ToolkitSettings{URL: "https://toolkit.example.com"}
	settings.Knowledge.Store.Provider = ports.KleiaToolkit
	index := client.StoreIndex(settings, func() ports.ToolkitSettings { return settings.Toolkit })
	ctx := context.Background()
	_, err := index.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 4})
	storeCode(t, "set model", err, errcode.KnowledgeStoreConsentRequired)
	_, err = index.Model(ctx)
	storeCode(t, "model", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "upsert", index.Upsert(ctx, ports.KnowledgeSource{}, nil), errcode.KnowledgeStoreConsentRequired)
	_, err = index.Search(ctx, ports.KnowledgeQuery{})
	storeCode(t, "search", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "forget", index.Forget(ctx, ports.KnowledgeRef{}), errcode.KnowledgeStoreConsentRequired)
	_, err = index.Sources(ctx)
	storeCode(t, "sources", err, errcode.KnowledgeStoreConsentRequired)
	storeCode(t, "check", index.Check(ctx), errcode.KnowledgeStoreConsentRequired)
	if memory.collection != "" {
		t.Error("the gateway was called")
	}
	// The consent given, the call goes on to the gateway, which is not at
	// that address here.
	settings.Knowledge.Store.ConsentedAt = time.Unix(1, 0)
	_, err = client.StoreIndex(settings, func() ports.ToolkitSettings { return settings.Toolkit }).Sources(ctx)
	storeCode(t, "consented", err, errcode.KnowledgeStoreUnreachable)
}

// The gateway sends up to 64 MiB (ADR 0084 § Transport): a list of
// sources over gRPC's default 4 MiB is received whole.
func TestSourcesOverFourMiBAreReceived(t *testing.T) {
	client, toolkit, memory := withIndex(t, installation)
	ref := strings.Repeat("r", 1<<10)
	for i := range 6 << 10 { // 6 MiB of references
		memory.sources = append(memory.sources, ports.KnowledgeSource{
			KnowledgeRef: ports.KnowledgeRef{Kind: "file", Ref: fmt.Sprintf("/%d/%s", i, ref)}, Fingerprint: "f",
		})
	}
	got, err := client.Index(toolkit).Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(memory.sources) {
		t.Errorf("%d sources, want %d", len(got), len(memory.sources))
	}
}

// A store index reads the toolkit's settings at each call: a key saved
// after it was opened goes with its next call, with no new index.
func TestTheStoreIndexReadsTheToolkitsCurrentKey(t *testing.T) {
	memory := &memoryIndex{}
	servers := &gateways{listener: map[string]*bufconn.Listener{}}
	listener := bufconn.Listen(1 << 20)
	grpcServer := server.New(gateway.New(gateway.Dependencies{Upstreams: gateway.Upstreams{Index: func(string) (gateway.Index, error) {
		return memory, nil
	}}, Version: "v-test"}), gateway.SingleKey(gatewayKey))
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	servers.listener["127.0.0.1:8765"] = listener
	secrets := &vault{}
	secrets.set(gatewayKey)
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial, Secrets: secrets, Installation: installation})
	t.Cleanup(func() { _ = client.Close() })
	var (
		mu       sync.Mutex
		settings ports.Settings
	)
	settings.Knowledge.Store.Provider = ports.KleiaToolkit
	index := client.StoreIndex(settings, func() ports.ToolkitSettings {
		mu.Lock()
		defer mu.Unlock()
		return settings.Toolkit
	})
	ctx := context.Background()
	if _, err := index.Sources(ctx); err == nil {
		t.Fatal("the gateway answered a call with no key")
	}
	mu.Lock()
	settings.Toolkit = saved
	mu.Unlock()
	if _, err := index.Sources(ctx); err != nil {
		t.Errorf("with the key saved since: %v", err)
	}
}

func TestTheIndexCallsReachThisInstallationsIndex(t *testing.T) {
	client, toolkit, memory := withIndex(t, installation)
	index := client.Index(toolkit)
	background := context.Background()
	if _, err := index.SetModel(background, ports.EmbeddingModel{ID: "m", Dimensions: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Model(background); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Search(background, ports.KnowledgeQuery{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := index.Forget(background, ports.KnowledgeRef{Kind: "file", Ref: "/a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Sources(background); err != nil {
		t.Fatal(err)
	}
	if err := client.CheckIndex(background, toolkit); err != nil {
		t.Fatal(err)
	}
	if memory.collection != "kleia-"+installation {
		t.Errorf("collection %q", memory.collection)
	}
}

func TestAnUnreachableGatewayIsTheStoresFailure(t *testing.T) {
	client, _, _ := withIndex(t, installation)
	ctx := context.Background()
	for name, toolkit := range map[string]ports.ToolkitSettings{
		"no gateway there": {URL: "http://127.0.0.1:9999"},
		"a bad address":    {URL: "ftp://toolkit"},
	} {
		index := client.Index(toolkit)
		_, err := index.SetModel(ctx, ports.EmbeddingModel{ID: "m", Dimensions: 4})
		storeCode(t, name+" set model", err, errcode.KnowledgeStoreUnreachable)
		_, err = index.Model(ctx)
		storeCode(t, name+" model", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" upsert", index.Upsert(ctx, ports.KnowledgeSource{}, nil), errcode.KnowledgeStoreUnreachable)
		_, err = index.Search(ctx, ports.KnowledgeQuery{})
		storeCode(t, name+" search", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" forget", index.Forget(ctx, ports.KnowledgeRef{}), errcode.KnowledgeStoreUnreachable)
		_, err = index.Sources(ctx)
		storeCode(t, name+" sources", err, errcode.KnowledgeStoreUnreachable)
		storeCode(t, name+" check", index.Check(ctx), errcode.KnowledgeStoreUnreachable)
	}
}

// The toolkit's key on the Index calls (E45-2): a key that cannot be sent
// is the store's key failure, never a call.
func TestAnIndexKeyThatCannotBeSentIsTheStoresKeyFailure(t *testing.T) {
	secrets := &vault{}
	servers := &gateways{}
	memory := &memoryIndex{}
	servers.start(t, "192.168.1.20:8765", gateway.Upstreams{Index: func(caller string) (gateway.Index, error) {
		memory.collection = caller
		return memory, nil
	}})
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial, Secrets: secrets, Installation: installation})
	t.Cleanup(func() { _ = client.Close() })
	for code, toolkit := range map[errcode.Code]ports.ToolkitSettings{
		errcode.SettingsInsecureTransport:  {URL: "http://192.168.1.20:8765", APIKey: ports.ToolkitKeyRef("http://192.168.1.20:8765"), APIKeyFor: "http://192.168.1.20:8765"},
		errcode.SettingsProviderKeyMissing: {URL: "https://192.168.1.20:8765", APIKey: ports.ToolkitKeyRef("https://192.168.1.20:8765"), APIKeyFor: "https://192.168.1.20:8765"},
	} {
		_, err := client.Index(toolkit).Sources(context.Background())
		storeCode(t, string(code), err, code)
		if !errors.Is(err, ports.ErrKnowledgeStoreKey) {
			t.Errorf("%s: %v is not the store's key failure", code, err)
		}
	}
	if memory.collection != "" {
		t.Error("the gateway was called")
	}
}
