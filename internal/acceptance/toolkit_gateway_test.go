package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// The Kleia toolkit gateway of the scenarios (ADR 0084): the real gateway
// core and gRPC server on an in-memory listener, its embeddings upstream
// the fake OpenAI-compatible server of the scenario (providerServer). The
// desktop's toolkitgrpc.Client reaches it through gatewayDialer, by the
// host:port of the toolkit's address: no port is opened. An interceptor
// records each call the gateway received, its method and metadata.

// gatewayCall is a call the fake gateway received.
type gatewayCall struct {
	method string
	md     metadata.MD
}

// fakeGateway is one gateway, at url. The scenario's steps start and stop
// it; the server's goroutines record its calls.
type fakeGateway struct {
	url      string
	addr     string // host:port of url
	upstream *providerServer
	srv      *grpc.Server
	key      string // the key the gateway requires; "" for none (E45-2)
	// index is the gateway's Qdrant upstream (E45-5); nil: no index.
	index *qdrantFake

	mu    sync.Mutex
	calls []gatewayCall
}

var (
	gatewaysMu sync.Mutex
	// gateways are the listeners of the running gateways, by address.
	gateways = map[string]*bufconn.Listener{}
	// gatewayPorts gives each gateway its own loopback address.
	gatewayPorts atomic.Int32
)

// gatewayDialer reaches the fake gateway listening at addr.
func gatewayDialer(ctx context.Context, addr string) (net.Conn, error) {
	gatewaysMu.Lock()
	lis, ok := gateways[addr]
	gatewaysMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("no gateway at %s", addr)
	}
	return lis.DialContext(ctx)
}

// newToolkitClient is the desktop's client of the gateways of the scenario.
func newToolkitClient() *toolkitgrpc.Client {
	return toolkitgrpc.New(toolkitgrpc.Options{Dialer: gatewayDialer})
}

// startGateway starts a gateway on a new loopback address, its embeddings
// upstream at upstream (nil: the capability is not configured).
func startGateway(upstream *providerServer) (*fakeGateway, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", 40000+gatewayPorts.Add(1))
	g := &fakeGateway{url: "http://" + addr, addr: addr, upstream: upstream}
	return g, g.serve()
}

// startKeyedGateway starts a gateway like startGateway, requiring key
// (E45-2): the recorder runs after the key check, so a refused call is not
// recorded.
func startKeyedGateway(upstream *providerServer, key string) (*fakeGateway, error) {
	addr := fmt.Sprintf("127.0.0.1:%d", 40000+gatewayPorts.Add(1))
	g := &fakeGateway{url: "http://" + addr, addr: addr, upstream: upstream, key: key}
	return g, g.serve()
}

// serve (re)starts the gateway at its address, over its upstream.
func (g *fakeGateway) serve() error {
	up := gateway.Upstreams{}
	if g.upstream != nil {
		e, err := embedder.NewProvider(embedder.ProviderOptions{
			Provider: ports.ProviderConfig{ID: ports.KleiaToolkit, Kind: "openai", BaseURL: g.upstream.URL + "/v1", Local: true},
			Model:    ports.ToolkitEmbeddingModel, Unsized: true,
		})
		if err != nil {
			return err
		}
		up.Embedder = e
	}
	if g.index != nil {
		up.Index = g.openIndex
	}
	record := grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		g.mu.Lock()
		g.calls = append(g.calls, gatewayCall{method: info.FullMethod, md: md.Copy()})
		g.mu.Unlock()
		return next(ctx, req)
	})
	recordStream := grpc.ChainStreamInterceptor(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
		md, _ := metadata.FromIncomingContext(ss.Context())
		g.mu.Lock()
		g.calls = append(g.calls, gatewayCall{method: info.FullMethod, md: md.Copy()})
		g.mu.Unlock()
		return next(srv, ss)
	})
	lis := bufconn.Listen(1 << 20)
	srv := server.New(gateway.New(gateway.Deps{Upstreams: up, Version: "acceptance"}), gateway.SingleKey(g.key), record, recordStream)
	go func() { _ = srv.Serve(lis) }()
	g.srv = srv
	gatewaysMu.Lock()
	gateways[g.addr] = lis
	gatewaysMu.Unlock()
	return nil
}

// withoutEmbeddings restarts the gateway at the same address with no
// embeddings upstream.
func (g *fakeGateway) withoutEmbeddings() error {
	g.stop()
	if g.upstream != nil {
		g.upstream.Close()
		g.upstream = nil
	}
	return g.serve()
}

// stop stops the gateway: a call to its address fails, as to a gateway
// that is down.
func (g *fakeGateway) stop() {
	gatewaysMu.Lock()
	delete(gateways, g.addr)
	gatewaysMu.Unlock()
	g.srv.Stop()
}

// Close stops the gateway and its upstream.
func (g *fakeGateway) Close() {
	g.stop()
	if g.upstream != nil {
		g.upstream.Close()
	}
}

// received is what the gateway received, in order.
func (g *fakeGateway) received() []gatewayCall {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]gatewayCall(nil), g.calls...)
}

// embedCalls are the Embeddings.Embed calls the gateway received.
func (g *fakeGateway) embedCalls() []gatewayCall {
	var out []gatewayCall
	for _, c := range g.received() {
		if c.method == "/kleia.toolkit.v1.Embeddings/Embed" {
			out = append(out, c)
		}
	}
	return out
}

// withoutCredential checks that no call carried an authorization metadata.
func withoutCredential(calls []gatewayCall) error {
	for _, c := range calls {
		if auth := c.md.Get("authorization"); len(auth) != 0 {
			return fmt.Errorf("%s carried a credential", c.method)
		}
	}
	return nil
}

// upstreamRequests checks that every request the upstream received went to
// /v1/embeddings for the model, without credential (the gateway sends
// none to llama-server).
func upstreamRequests(reqs []providerRequest, model string) error {
	if len(reqs) == 0 {
		return errors.New("the embeddings upstream received no request")
	}
	for _, r := range reqs {
		if r.auth != "" || r.model != model || r.path != "/v1/embeddings" {
			return fmt.Errorf("upstream request %+v, want %s on /v1/embeddings", r, model)
		}
	}
	return nil
}

// methodName is a method's full name as a step names it:
// "kleia.toolkit.v1.Embeddings/Model".
func methodName(full string) string { return strings.TrimPrefix(full, "/") }

// openIndex is the gateway's Index upstream: the Qdrant index of a
// collection on the gateway's fake Qdrant server, as cmd/toolkit-gateway
// opens it.
func (g *fakeGateway) openIndex(collection string) (gateway.Index, error) {
	idx, err := openQdrantIndex(qdrantRig{url: g.index.url(), collection: collection, dial: g.index.dialOptions()})
	if err != nil {
		return nil, err
	}
	x, ok := idx.(gateway.Index)
	if !ok {
		return nil, fmt.Errorf("the Qdrant index %T has no Check", idx)
	}
	return x, nil
}

// moveTo restarts the gateway, with its upstreams, at addr (host:port).
func (g *fakeGateway) moveTo(addr string) error {
	g.stop()
	g.addr, g.url = addr, "http://"+addr
	return g.serve()
}

// toolkitAt is the toolkit's settings naming the gateway g.
func toolkitAt(g *fakeGateway) ports.ToolkitSettings { return ports.ToolkitSettings{URL: g.url} }
