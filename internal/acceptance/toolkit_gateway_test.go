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
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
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
	// req is a unary call's request; nil for a stream.
	req any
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
	// jobs are its documents' upstreams and stores (E45-3); nil: none.
	jobs *gatewayJobs

	mu    sync.Mutex
	calls []gatewayCall
	// answered counts the calls of each method, for gatewayJobs.lose.
	answered map[string]int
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
	deps := gateway.Dependencies{Upstreams: up, Version: "acceptance"}
	ids := gateway.SingleKey(g.key)
	if g.jobs != nil {
		if err := g.jobs.wire(&deps); err != nil {
			return err
		}
		if g.key == "" {
			ids = jobIdentities{}
		}
	}
	record := grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		if g.record(ctx, info.FullMethod, req) {
			// The gateway did the work; its answer never reaches the client.
			if _, err := next(ctx, req); err != nil {
				return nil, err
			}
			return nil, status.Error(codes.Unavailable, "the answer was lost")
		}
		return next(ctx, req)
	})
	recordStreams := grpc.ChainStreamInterceptor(func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
		g.record(ss.Context(), info.FullMethod, nil)
		return next(srv, ss)
	})
	lis := bufconn.Listen(1 << 20)
	core := gateway.New(deps)
	srv := server.New(core, ids, record, recordStreams)
	go func() { _ = srv.Serve(lis) }()
	g.srv = srv
	if g.jobs != nil {
		g.jobs.run(core)
	}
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
// that is down. Its jobs stop too; their stores stay.
func (g *fakeGateway) stop() {
	gatewaysMu.Lock()
	delete(gateways, g.addr)
	gatewaysMu.Unlock()
	g.srv.Stop()
	if g.jobs != nil {
		g.jobs.stop()
	}
}

// record records a call the gateway received, and tells whether its answer
// is the one gatewayJobs.lose names.
func (g *fakeGateway) record(ctx context.Context, method string, req any) bool {
	md, _ := metadata.FromIncomingContext(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, gatewayCall{method: method, md: md.Copy(), req: req})
	if g.answered == nil {
		g.answered = map[string]int{}
	}
	g.answered[method]++
	return g.jobs != nil && g.jobs.lose[methodName(method)] == g.answered[method]
}

// Close stops the gateway and its upstream.
func (g *fakeGateway) Close() {
	g.stop()
	if g.upstream != nil {
		g.upstream.Close()
	}
	if g.jobs != nil {
		g.jobs.close()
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

// oldToolkit is a gateway of another API revision (E45-6): a fake
// Toolkit server whose Info answers {server_version "0.0.0-old",
// api_revision} and whose CheckKey accepts any caller, and grpc.health.v1
// SERVING, on an in-memory listener. It registers no other service: a call
// to one is Unimplemented, recorded like the others.
type oldToolkit struct {
	toolkitpb.UnimplementedToolkitServer

	url, addr string
	revision  uint32
	srv       *grpc.Server

	mu    sync.Mutex
	calls []gatewayCall
}

// startOldToolkit starts an old toolkit of API revision revision on a new
// loopback address.
func startOldToolkit(revision uint32) *oldToolkit {
	addr := fmt.Sprintf("127.0.0.1:%d", 40000+gatewayPorts.Add(1))
	o := &oldToolkit{url: "http://" + addr, addr: addr, revision: revision}
	unknown := func(_ any, stream grpc.ServerStream) error {
		method, _ := grpc.MethodFromServerStream(stream)
		o.recordCall(stream.Context(), method)
		return status.Errorf(codes.Unimplemented, "unknown method %s", method)
	}
	o.srv = grpc.NewServer(grpc.UnknownServiceHandler(unknown),
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			o.recordCall(ctx, info.FullMethod)
			return next(ctx, req)
		}))
	toolkitpb.RegisterToolkitServer(o.srv, o)
	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(o.srv, hs)
	lis := bufconn.Listen(1 << 20)
	go func() { _ = o.srv.Serve(lis) }()
	gatewaysMu.Lock()
	gateways[addr] = lis
	gatewaysMu.Unlock()
	return o
}

func (o *oldToolkit) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	return &toolkitpb.InfoResponse{ServerVersion: "0.0.0-old", ApiRevision: o.revision}, nil
}

func (o *oldToolkit) CheckKey(context.Context, *toolkitpb.CheckKeyRequest) (*toolkitpb.CheckKeyResponse, error) {
	return &toolkitpb.CheckKeyResponse{}, nil
}

func (o *oldToolkit) recordCall(ctx context.Context, method string) {
	md, _ := metadata.FromIncomingContext(ctx)
	o.mu.Lock()
	o.calls = append(o.calls, gatewayCall{method: method, md: md.Copy()})
	o.mu.Unlock()
}

// received is what the old toolkit received, in order.
func (o *oldToolkit) received() []gatewayCall {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]gatewayCall(nil), o.calls...)
}

// stop stops the old toolkit: its address answers no more.
func (o *oldToolkit) stop() {
	gatewaysMu.Lock()
	delete(gateways, o.addr)
	gatewaysMu.Unlock()
	o.srv.Stop()
}

// upgrade replaces the old toolkit by the current gateway at the same
// address, its embeddings upstream serving vectors of dims values.
func (o *oldToolkit) upgrade(dims int) (*fakeGateway, error) {
	o.stop()
	g := &fakeGateway{url: o.url, addr: o.addr, upstream: fakeUpstream(dims)}
	return g, g.serve()
}

// after checks that the first of calls, and only it, is first (the
// Toolkit.Info the client asks before its first capability call on a
// connection, E45-6), without credential, and returns the calls after it.
func after(calls []gatewayCall, first string) ([]gatewayCall, error) {
	if len(calls) == 0 || methodName(calls[0].method) != first {
		return nil, fmt.Errorf("the gateway was not asked %s first: %+v", first, calls)
	}
	if err := withoutCredential(calls[:1]); err != nil {
		return nil, err
	}
	rest := calls[1:]
	for _, c := range rest {
		if methodName(c.method) == first {
			return nil, fmt.Errorf("the gateway was asked %s again", first)
		}
	}
	return rest, nil
}
