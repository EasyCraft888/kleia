package toolkitgrpc_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// gateways are in-memory gateways by address: the client's dialer.
type gateways struct {
	mu       sync.Mutex
	listener map[string]*bufconn.Listener
	dial     []string
}

func (servers *gateways) start(t *testing.T, address string, upstreams gateway.Upstreams) *grpc.Server {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := server.New(gateway.New(gateway.Dependencies{Upstreams: upstreams, Version: "v-test"}), gateway.SingleKey(""))
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	servers.mu.Lock()
	defer servers.mu.Unlock()
	if servers.listener == nil {
		servers.listener = map[string]*bufconn.Listener{}
	}
	servers.listener[address] = listener
	return grpcServer
}

func (servers *gateways) Dial(ctx context.Context, address string) (net.Conn, error) {
	servers.mu.Lock()
	listener, ok := servers.listener[address]
	servers.dial = append(servers.dial, address)
	servers.mu.Unlock()
	if !ok {
		return nil, errors.New("no gateway at " + address)
	}
	return listener.DialContext(ctx)
}

func setup(t *testing.T, upstreams gateway.Upstreams) (*toolkitgrpc.Client, ports.ToolkitSettings, *gateways) {
	t.Helper()
	servers := &gateways{}
	servers.start(t, "127.0.0.1:8765", upstreams)
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial})
	t.Cleanup(func() { _ = client.Close() })
	return client, ports.ToolkitSettings{}, servers
}

func TestEmbedderThroughTheGateway(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: upstream})
	remote := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 4)
	if remote.Model() != (ports.EmbeddingModel{ID: "kleia_toolkit/" + ports.ToolkitEmbeddingModel, Dimensions: 4}) {
		t.Errorf("model %+v", remote.Model())
	}
	texts := make([]string, embedder.DefaultBatch+3)
	for i := range texts {
		texts[i] = "text"
	}
	vectors, err := remote.Embed(context.Background(), ports.EmbedQuery, texts)
	if err != nil || len(vectors) != len(texts) {
		t.Fatalf("%d vectors, %v", len(vectors), err)
	}
	calls := upstream.Calls()
	if len(calls) != 2 || calls[0].Purpose != ports.EmbedQuery || len(calls[1].Texts) != 3 {
		t.Errorf("calls %+v", calls)
	}
	if vectors, err := remote.Embed(context.Background(), ports.EmbedQuery, nil); vectors != nil || err != nil {
		t.Errorf("empty batch: %v, %v", vectors, err)
	}
}

func TestEmbedderChecksTheVectors(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: upstream})
	if _, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 8).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("wrong size: %v", err)
	}
	if _, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); err != nil {
		t.Errorf("unchecked size: %v", err)
	}
}

func TestEmbedderErrorsKeepTheirCodes(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: upstream})
	upstream.Fail(ports.ErrEmbeddingRateLimited)
	_, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if !errors.Is(err, ports.ErrEmbeddingRateLimited) || embedder.Code(err) != errcode.KnowledgeEmbedderRateLimited {
		t.Errorf("rate limited: %v", err)
	}
	_, err = client.Embedder(toolkit, "other", 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("another model: %v", err)
	}
	gone := ports.ToolkitSettings{URL: "http://127.0.0.1:9"}
	_, err = client.Embedder(gone, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unreachable: %v", err)
	}
	bad := ports.ToolkitSettings{URL: "ftp://x"}
	if _, err := client.Embedder(bad, "m", 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad address: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 4).Embed(ctx, ports.EmbedDocument, []string{"x"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestProbeEmbeddings(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 6})
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: upstream})
	if dimensions, err := client.ProbeEmbeddings(context.Background(), toolkit, ports.ToolkitEmbeddingModel); err != nil || dimensions != 6 {
		t.Fatalf("probe: %d, %v", dimensions, err)
	}
	if calls := upstream.Calls(); len(calls) != 1 || !slices.Equal(calls[0].Texts, []string{"kleia"}) {
		t.Errorf("the gateway measured with %+v", calls)
	}
	_, err := client.ProbeEmbeddings(context.Background(), toolkit, "other")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("another model: %v", err)
	}
	none, noneToolkit, _ := setup(t, gateway.Upstreams{})
	_, err = none.ProbeEmbeddings(context.Background(), noneToolkit, "")
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "embedding" {
		t.Errorf("not configured: %v", err)
	}
	if _, err := client.ProbeEmbeddings(context.Background(), ports.ToolkitSettings{URL: "http://127.0.0.1:9"}, ""); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unreachable: %v", err)
	}
	if _, err := client.ProbeEmbeddings(context.Background(), ports.ToolkitSettings{URL: "ftp://x"}, ""); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad address: %v", err)
	}
}

type emptyVector struct{ ports.Embedder }

func (emptyVector) Embed(context.Context, ports.EmbedPurpose, []string) ([][]float32, error) {
	return [][]float32{{}}, nil
}

func TestTheGatewayAnswersAWrongNumberOfVectors(t *testing.T) {
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: emptyVector{}})
	if _, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"a", "b"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("one vector for two texts: %v", err)
	}
	if _, err := client.Embedder(toolkit, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("an empty vector: %v", err)
	}
}

func TestHealthAndInfo(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: upstream})
	if !client.Health(context.Background(), toolkit) {
		t.Error("a running gateway does not answer")
	}
	for _, other := range []ports.ToolkitSettings{{URL: "http://127.0.0.1:9"}, {URL: "ftp://x"}} {
		if client.Health(context.Background(), other) {
			t.Errorf("%s answers", other.URL)
		}
	}
	info, err := client.Info(context.Background(), toolkit)
	if err != nil || info.Version != "v-test" || info.APIRevision != gateway.APIRevision || !slices.Equal(info.Capabilities, []ports.Capability{ports.CapabilityEmbedding}) {
		t.Errorf("info %+v, %v", info, err)
	}
	_, err = client.Info(context.Background(), ports.ToolkitSettings{URL: "http://127.0.0.1:9"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("info unreachable: %v", err)
	}
	if _, err := client.Info(context.Background(), ports.ToolkitSettings{URL: "ftp://x"}); err == nil {
		t.Error("info on a bad address")
	}
}

func TestOneConnectionPerAddress(t *testing.T) {
	upstream := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	client, toolkit, servers := setup(t, gateway.Upstreams{Embedder: upstream})
	servers.start(t, "127.0.0.1:9000", gateway.Upstreams{Embedder: upstream})
	second := ports.ToolkitSettings{URL: "http://127.0.0.1:9000/"}
	for _, target := range []ports.ToolkitSettings{toolkit, toolkit, second, second} {
		if !client.Health(context.Background(), target) {
			t.Fatalf("%s does not answer", target.BaseURL())
		}
	}
	servers.mu.Lock()
	dialled := slices.Clone(servers.dial)
	servers.mu.Unlock()
	if !slices.Equal(dialled, []string{"127.0.0.1:8765", "127.0.0.1:9000"}) {
		t.Errorf("dialled %v", dialled)
	}
	if err := client.Close(); err != nil {
		t.Error(err)
	}
	if err := client.Close(); err != nil {
		t.Error(err)
	}
}

func TestDialTarget(t *testing.T) {
	for url, want := range map[string]string{
		"http://127.0.0.1:8765":         "127.0.0.1:8765",
		"http://toolkit.local/v1":       "toolkit.local:80",
		"https://toolkit.example.com":   "toolkit.example.com:443",
		"https://[::1]:8443/some/path/": "[::1]:8443",
	} {
		got, transport, err := toolkitgrpc.DialTarget(url)
		if err != nil || got != want {
			t.Errorf("%s: %q, %v", url, got, err)
			continue
		}
		if tls := transport.Info().SecurityProtocol == "tls"; tls != strings.HasPrefix(url, "https") {
			t.Errorf("%s: security %s", url, transport.Info().SecurityProtocol)
		}
	}
	for _, url := range []string{"ftp://x", "http://", "::"} {
		if _, _, err := toolkitgrpc.DialTarget(url); err == nil {
			t.Errorf("%s accepted", url)
		}
	}
}

func TestBatches(t *testing.T) {
	big := strings.Repeat("x", toolkitgrpc.MaxBatchBytes-10)
	got := toolkitgrpc.Batches([]string{"a", big, "b", big, big})
	sizes := make([]int, len(got))
	for i, batch := range got {
		sizes[i] = len(batch)
	}
	if !slices.Equal(sizes, []int{3, 1, 1}) {
		t.Errorf("batches of %v", sizes)
	}
}

var _ toolkitpb.EmbeddingsClient = toolkitpb.NewEmbeddingsClient(nil)

// held is an upstream whose Embed waits for release once entered.
type held struct {
	*embeddertest.Embedder
	entered, release chan struct{}
}

func newHeld() *held {
	return &held{
		Embedder: embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4}),
		entered:  make(chan struct{}, 1), release: make(chan struct{}),
	}
}

func (blocking *held) Embed(ctx context.Context, purpose ports.EmbedPurpose, texts []string) ([][]float32, error) {
	blocking.entered <- struct{}{}
	<-blocking.release
	return blocking.Embedder.Embed(ctx, purpose, texts)
}

// embedInBackground starts an Embed through embedder and waits until the gateway
// holds it.
func embedInBackground(embedder ports.Embedder, blocking *held) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := embedder.Embed(context.Background(), ports.EmbedDocument, []string{"a"})
		done <- err
	}()
	<-blocking.entered
	return done
}

func TestASettingsChangeDoesNotCloseAConnectionInUse(t *testing.T) {
	blocking := newHeld()
	client, toolkit, servers := setup(t, gateway.Upstreams{Embedder: blocking})
	servers.start(t, "127.0.0.1:9000", gateway.Upstreams{Embedder: blocking})
	done := embedInBackground(client.Embedder(toolkit, "", 4), blocking)
	// Another address becomes the current one while the call runs.
	if !client.Health(context.Background(), ports.ToolkitSettings{URL: "http://127.0.0.1:9000/"}) {
		t.Fatal("the second gateway does not answer")
	}
	close(blocking.release)
	if err := <-done; err != nil {
		t.Fatalf("the call in flight failed: %v", err)
	}
	// Its last call over, the old connection is closed: using the first
	// address again dials it again.
	if !client.Health(context.Background(), toolkit) {
		t.Fatal("the first gateway does not answer")
	}
	servers.mu.Lock()
	dialled := slices.Clone(servers.dial)
	servers.mu.Unlock()
	if !slices.Equal(dialled, []string{"127.0.0.1:8765", "127.0.0.1:9000", "127.0.0.1:8765"}) {
		t.Errorf("dialled %v", dialled)
	}
}

func TestAConnectionClosedUnderACallIsNoCancel(t *testing.T) {
	blocking := newHeld()
	client, toolkit, _ := setup(t, gateway.Upstreams{Embedder: blocking})
	done := embedInBackground(client.Embedder(toolkit, "", 4), blocking)
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	err := <-done
	close(blocking.release)
	if errors.Is(err, context.Canceled) || !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("closed under the call: %v", err)
	}
}
