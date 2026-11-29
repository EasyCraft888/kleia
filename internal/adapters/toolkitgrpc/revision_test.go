package toolkitgrpc_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// versioned is a gateway of a chosen API revision (E45-6): its Info
// answers revision (or info's error), its Embeddings.Model a model when
// embeds, and any other method is Unimplemented. It records the methods
// it is called on.
type versioned struct {
	toolkitpb.UnimplementedToolkitServer
	toolkitpb.UnimplementedEmbeddingsServer

	mu       sync.Mutex
	revision uint32
	info     error
	calls    []string
}

func (v *versioned) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return &toolkitpb.InfoResponse{ServerVersion: "0.0.0-old", ApiRevision: v.revision}, v.info
}

func (v *versioned) Model(context.Context, *toolkitpb.ModelRequest) (*toolkitpb.ModelResponse, error) {
	return &toolkitpb.ModelResponse{Id: "m", Dimensions: 4}, nil
}

func (v *versioned) set(revision uint32, info error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.revision, v.info = revision, info
}

func (v *versioned) record(method string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.calls = append(v.calls, method)
}

func (v *versioned) count(method string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := 0
	for _, c := range v.calls {
		if c == method {
			n++
		}
	}
	return n
}

// startVersioned serves v at 127.0.0.1:8765, with Embeddings when embeds.
func startVersioned(t *testing.T, v *versioned, embeds bool) (*toolkitgrpc.Client, ports.ToolkitSettings) {
	t.Helper()
	unknown := func(_ any, stream grpc.ServerStream) error {
		method, _ := grpc.MethodFromServerStream(stream)
		v.record(method)
		return status.Error(codes.Unimplemented, "unknown")
	}
	srv := grpc.NewServer(grpc.UnknownServiceHandler(unknown),
		grpc.ChainUnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			v.record(info.FullMethod)
			return next(ctx, req)
		}))
	toolkitpb.RegisterToolkitServer(srv, v)
	if embeds {
		toolkitpb.RegisterEmbeddingsServer(srv, v)
	}
	lis := bufconn.Listen(1 << 20)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	g := &gateways{lis: map[string]*bufconn.Listener{"127.0.0.1:8765": lis}}
	c := toolkitgrpc.New(toolkitgrpc.Options{Dialer: g.Dial})
	t.Cleanup(func() { _ = c.Close() })
	return c, ports.ToolkitSettings{}
}

func wantOutdated(t *testing.T, err error, found string) {
	t.Helper()
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.SettingsToolkitOutdated || !errors.Is(err, wire.ErrOutdated) ||
		c.Params["id"] != ports.KleiaToolkit || c.Params["required"] != "1" || c.Params["found"] != found {
		t.Fatalf("error %v, want settings.toolkit_outdated found %s", err, found)
	}
}

func TestRequiredRevisionIsServedByTheGateway(t *testing.T) {
	if toolkitgrpc.RequiredAPIRevision > gateway.APIRevision {
		t.Errorf("the client needs revision %d, the gateway serves %d", toolkitgrpc.RequiredAPIRevision, gateway.APIRevision)
	}
}

func TestOutdatedGatewayIsNotCalled(t *testing.T) {
	v := &versioned{revision: 0}
	c, ts := startVersioned(t, v, true)
	_, err := c.ProbeEmbeddings(context.Background(), ts, "")
	wantOutdated(t, err, "0")
	if _, err := c.Embedder(ts, "m", 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"}); err == nil {
		t.Fatal("the embedding passed")
	}
	if n := v.count(toolkitpb.Embeddings_Model_FullMethodName) + v.count(toolkitpb.Embeddings_Embed_FullMethodName); n != 0 {
		t.Errorf("%d capability calls sent", n)
	}
	if n := v.count(toolkitpb.Toolkit_Info_FullMethodName); n != 2 {
		t.Errorf("Info asked %d times, want 2: an outdated verdict is not kept", n)
	}
}

func TestGatewayWithoutInfoIsOutdated(t *testing.T) {
	v := &versioned{info: status.Error(codes.Unimplemented, "unknown method")}
	c, ts := startVersioned(t, v, true)
	_, err := c.ProbeEmbeddings(context.Background(), ts, "")
	wantOutdated(t, err, "0")
	version, err := c.CheckRevision(context.Background(), ts)
	wantOutdated(t, err, "0")
	if version != "" {
		t.Errorf("version %q", version)
	}
}

func TestPassingRevisionIsKeptForTheConnection(t *testing.T) {
	v := &versioned{revision: 2}
	c, ts := startVersioned(t, v, true)
	for range 2 {
		if dims, err := c.ProbeEmbeddings(context.Background(), ts, ""); err != nil || dims != 4 {
			t.Fatalf("%d, %v", dims, err)
		}
	}
	if n := v.count(toolkitpb.Toolkit_Info_FullMethodName); n != 1 {
		t.Errorf("Info asked %d times, want 1", n)
	}
	if version, err := c.CheckRevision(context.Background(), ts); err != nil || version != "0.0.0-old" {
		t.Errorf("CheckRevision: %q, %v", version, err)
	}
}

func TestInfoFailureNeitherBlocksNorIsKept(t *testing.T) {
	v := &versioned{revision: 1, info: status.Error(codes.Internal, "boom")}
	c, ts := startVersioned(t, v, true)
	if _, err := c.ProbeEmbeddings(context.Background(), ts, ""); err != nil {
		t.Fatalf("the call was blocked: %v", err)
	}
	v.set(0, nil)
	_, err := c.ProbeEmbeddings(context.Background(), ts, "")
	wantOutdated(t, err, "0")
	if _, err := c.CheckRevision(context.Background(), ts); err == nil {
		t.Error("CheckRevision passed an outdated gateway")
	}
	v.set(1, status.Error(codes.Internal, "boom"))
	if _, err := c.CheckRevision(context.Background(), ts); err == nil || errors.Is(err, wire.ErrOutdated) {
		t.Errorf("CheckRevision: %v, want Info's failure", err)
	}
}

func TestUnknownMethodForgetsThePass(t *testing.T) {
	v := &versioned{revision: 1}
	c, ts := startVersioned(t, v, false)
	_, err := c.ProbeEmbeddings(context.Background(), ts, "")
	if code, ok := errcode.As(err); !ok || code.Code != errcode.SettingsProviderUnsupported {
		t.Fatalf("error %v, want settings.provider_unsupported", err)
	}
	v.set(0, nil)
	_, err = c.ProbeEmbeddings(context.Background(), ts, "")
	wantOutdated(t, err, "0")
}

func TestStreamsAreCheckedToo(t *testing.T) {
	v := &versioned{revision: 1}
	c, ts := startVersioned(t, v, false)
	conn, release, err := toolkitgrpc.Conn(c, ts)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	desc := &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}
	s, err := conn.NewStream(context.Background(), desc, "/kleia.toolkit.v1.Uploads/Put")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecvMsg(&toolkitpb.InfoResponse{}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("RecvMsg: %v", err)
	}
	v.set(0, nil)
	_, err = conn.NewStream(context.Background(), desc, "/kleia.toolkit.v1.Uploads/Put")
	wantOutdated(t, wire.FromStatus(context.Background(), "", err), "0")
	if n := v.count("/kleia.toolkit.v1.Uploads/Put"); n != 1 {
		t.Errorf("%d streams sent, want 1", n)
	}
}
