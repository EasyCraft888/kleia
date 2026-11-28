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
	mu   sync.Mutex
	lis  map[string]*bufconn.Listener
	dial []string
}

func (g *gateways) start(t *testing.T, addr string, up gateway.Upstreams) *grpc.Server {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := server.New(gateway.New(gateway.Deps{Upstreams: up, Version: "v-test"}), gateway.SingleKey(""))
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.lis == nil {
		g.lis = map[string]*bufconn.Listener{}
	}
	g.lis[addr] = lis
	return srv
}

func (g *gateways) Dial(ctx context.Context, addr string) (net.Conn, error) {
	g.mu.Lock()
	lis, ok := g.lis[addr]
	g.dial = append(g.dial, addr)
	g.mu.Unlock()
	if !ok {
		return nil, errors.New("no gateway at " + addr)
	}
	return lis.DialContext(ctx)
}

func setup(t *testing.T, up gateway.Upstreams) (*toolkitgrpc.Client, ports.ToolkitSettings, *gateways) {
	t.Helper()
	g := &gateways{}
	g.start(t, "127.0.0.1:8765", up)
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial})
	t.Cleanup(func() { _ = c.Close() })
	return c, ports.ToolkitSettings{}, g
}

func TestEmbedderThroughTheGateway(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: up})
	e := c.Embedder(ts, ports.ToolkitEmbeddingModel, 4)
	if e.Model() != (ports.EmbeddingModel{ID: "kleia_toolkit/" + ports.ToolkitEmbeddingModel, Dimensions: 4}) {
		t.Errorf("model %+v", e.Model())
	}
	texts := make([]string, embedder.DefaultBatch+3)
	for i := range texts {
		texts[i] = "text"
	}
	v, err := e.Embed(context.Background(), ports.EmbedQuery, texts)
	if err != nil || len(v) != len(texts) {
		t.Fatalf("%d vectors, %v", len(v), err)
	}
	calls := up.Calls()
	if len(calls) != 2 || calls[0].Purpose != ports.EmbedQuery || len(calls[1].Texts) != 3 {
		t.Errorf("calls %+v", calls)
	}
	if v, err := e.Embed(context.Background(), ports.EmbedQuery, nil); v != nil || err != nil {
		t.Errorf("empty batch: %v, %v", v, err)
	}
}

func TestEmbedderChecksTheVectors(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: up})
	if _, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 8).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("wrong size: %v", err)
	}
	if _, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); err != nil {
		t.Errorf("unchecked size: %v", err)
	}
}

func TestEmbedderErrorsKeepTheirCodes(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: up})
	up.Fail(ports.ErrEmbeddingRateLimited)
	_, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if !errors.Is(err, ports.ErrEmbeddingRateLimited) || embedder.Code(err) != errcode.KnowledgeEmbedderRateLimited {
		t.Errorf("rate limited: %v", err)
	}
	_, err = c.Embedder(ts, "other", 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if cd, ok := errcode.As(err); !ok || cd.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("another model: %v", err)
	}
	gone := ports.ToolkitSettings{URL: "http://127.0.0.1:9"}
	_, err = c.Embedder(gone, ports.ToolkitEmbeddingModel, 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"})
	if !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unreachable: %v", err)
	}
	bad := ports.ToolkitSettings{URL: "ftp://x"}
	if _, err := c.Embedder(bad, "m", 4).Embed(context.Background(), ports.EmbedDocument, []string{"x"}); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad address: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 4).Embed(ctx, ports.EmbedDocument, []string{"x"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestProbeEmbeddings(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 6})
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: up})
	if d, err := c.ProbeEmbeddings(context.Background(), ts, ports.ToolkitEmbeddingModel); err != nil || d != 6 {
		t.Fatalf("probe: %d, %v", d, err)
	}
	if calls := up.Calls(); len(calls) != 1 || !slices.Equal(calls[0].Texts, []string{"kleia"}) {
		t.Errorf("the gateway measured with %+v", calls)
	}
	_, err := c.ProbeEmbeddings(context.Background(), ts, "other")
	if cd, ok := errcode.As(err); !ok || cd.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("another model: %v", err)
	}
	none, nts, _ := setup(t, gateway.Upstreams{})
	_, err = none.ProbeEmbeddings(context.Background(), nts, "")
	if cd, ok := errcode.As(err); !ok || cd.Code != errcode.SettingsProviderUnsupported || cd.Params["capability"] != "embedding" {
		t.Errorf("not configured: %v", err)
	}
	if _, err := c.ProbeEmbeddings(context.Background(), ports.ToolkitSettings{URL: "http://127.0.0.1:9"}, ""); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unreachable: %v", err)
	}
	if _, err := c.ProbeEmbeddings(context.Background(), ports.ToolkitSettings{URL: "ftp://x"}, ""); !errors.Is(err, ports.ErrEmbeddingUnavailable) {
		t.Errorf("bad address: %v", err)
	}
}

type emptyVector struct{ ports.Embedder }

func (emptyVector) Embed(context.Context, ports.EmbedPurpose, []string) ([][]float32, error) {
	return [][]float32{{}}, nil
}

func TestTheGatewayAnswersAWrongNumberOfVectors(t *testing.T) {
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: emptyVector{}})
	if _, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"a", "b"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("one vector for two texts: %v", err)
	}
	if _, err := c.Embedder(ts, ports.ToolkitEmbeddingModel, 0).Embed(context.Background(), ports.EmbedDocument, []string{"a"}); !errors.Is(err, ports.ErrEmbeddingMismatch) {
		t.Errorf("an empty vector: %v", err)
	}
}

func TestHealthAndInfo(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	c, ts, _ := setup(t, gateway.Upstreams{Embedder: up})
	if !c.Health(context.Background(), ts) {
		t.Error("a running gateway does not answer")
	}
	for _, other := range []ports.ToolkitSettings{{URL: "http://127.0.0.1:9"}, {URL: "ftp://x"}} {
		if c.Health(context.Background(), other) {
			t.Errorf("%s answers", other.URL)
		}
	}
	info, err := c.Info(context.Background(), ts)
	if err != nil || info.Version != "v-test" || info.APIRevision != gateway.APIRevision || !slices.Equal(info.Capabilities, []ports.Capability{ports.CapabilityEmbedding}) {
		t.Errorf("info %+v, %v", info, err)
	}
	_, err = c.Info(context.Background(), ports.ToolkitSettings{URL: "http://127.0.0.1:9"})
	if cd, ok := errcode.As(err); !ok || cd.Code != errcode.SettingsProviderUnreachable {
		t.Errorf("info unreachable: %v", err)
	}
	if _, err := c.Info(context.Background(), ports.ToolkitSettings{URL: "ftp://x"}); err == nil {
		t.Error("info on a bad address")
	}
}

func TestOneConnectionPerAddress(t *testing.T) {
	up := embeddertest.New(ports.EmbeddingModel{ID: "u", Dimensions: 4})
	c, ts, g := setup(t, gateway.Upstreams{Embedder: up})
	g.start(t, "127.0.0.1:9000", gateway.Upstreams{Embedder: up})
	second := ports.ToolkitSettings{URL: "http://127.0.0.1:9000/"}
	for _, s := range []ports.ToolkitSettings{ts, ts, second, second} {
		if !c.Health(context.Background(), s) {
			t.Fatalf("%s does not answer", s.BaseURL())
		}
	}
	g.mu.Lock()
	dialled := slices.Clone(g.dial)
	g.mu.Unlock()
	if !slices.Equal(dialled, []string{"127.0.0.1:8765", "127.0.0.1:9000"}) {
		t.Errorf("dialled %v", dialled)
	}
	if err := c.Close(); err != nil {
		t.Error(err)
	}
	if err := c.Close(); err != nil {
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
		got, creds, err := toolkitgrpc.DialTarget(url)
		if err != nil || got != want {
			t.Errorf("%s: %q, %v", url, got, err)
			continue
		}
		if tls := creds.Info().SecurityProtocol == "tls"; tls != strings.HasPrefix(url, "https") {
			t.Errorf("%s: security %s", url, creds.Info().SecurityProtocol)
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
	for i, b := range got {
		sizes[i] = len(b)
	}
	if !slices.Equal(sizes, []int{3, 1, 1}) {
		t.Errorf("batches of %v", sizes)
	}
}

var _ toolkitpb.EmbeddingsClient = toolkitpb.NewEmbeddingsClient(nil)
