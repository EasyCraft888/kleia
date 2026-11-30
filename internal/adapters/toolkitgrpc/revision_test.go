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

func (fake *versioned) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	return &toolkitpb.InfoResponse{ServerVersion: "0.0.0-old", ApiRevision: fake.revision}, fake.info
}

func (fake *versioned) Model(context.Context, *toolkitpb.ModelRequest) (*toolkitpb.ModelResponse, error) {
	return &toolkitpb.ModelResponse{Id: "m", Dimensions: 4}, nil
}

func (fake *versioned) set(revision uint32, info error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.revision, fake.info = revision, info
}

func (fake *versioned) record(method string) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.calls = append(fake.calls, method)
}

func (fake *versioned) count(method string) int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	count := 0
	for _, call := range fake.calls {
		if call == method {
			count++
		}
	}
	return count
}

// startVersioned serves versionedGateway at 127.0.0.1:8765, with Embeddings when embeds.
func startVersioned(t *testing.T, versionedGateway *versioned, embeds bool) (*toolkitgrpc.Client, ports.ToolkitSettings) {
	t.Helper()
	unknown := func(_ any, stream grpc.ServerStream) error {
		method, _ := grpc.MethodFromServerStream(stream)
		versionedGateway.record(method)
		return status.Error(codes.Unimplemented, "unknown")
	}
	grpcServer := grpc.NewServer(grpc.UnknownServiceHandler(unknown),
		grpc.ChainUnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
			versionedGateway.record(info.FullMethod)
			return next(ctx, request)
		}))
	toolkitpb.RegisterToolkitServer(grpcServer, versionedGateway)
	if embeds {
		toolkitpb.RegisterEmbeddingsServer(grpcServer, versionedGateway)
	}
	listener := bufconn.Listen(1 << 20)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	servers := &gateways{listener: map[string]*bufconn.Listener{"127.0.0.1:8765": listener}}
	client := toolkitgrpc.New(toolkitgrpc.Options{Dialer: servers.Dial})
	t.Cleanup(func() { _ = client.Close() })
	return client, ports.ToolkitSettings{}
}

func wantOutdated(t *testing.T, err error, found string) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsToolkitOutdated || !errors.Is(err, wire.ErrOutdated) ||
		coded.Params["id"] != ports.KleiaToolkit || coded.Params["required"] != "1" || coded.Params["found"] != found {
		t.Fatalf("error %v, want settings.toolkit_outdated found %s", err, found)
	}
}

func TestRequiredRevisionIsServedByTheGateway(t *testing.T) {
	if toolkitgrpc.RequiredAPIRevision > gateway.APIRevision {
		t.Errorf("the client needs revision %d, the gateway serves %d", toolkitgrpc.RequiredAPIRevision, gateway.APIRevision)
	}
}

func TestOutdatedGatewayIsNotCalled(t *testing.T) {
	versionedGateway := &versioned{revision: 0}
	client, toolkit := startVersioned(t, versionedGateway, true)
	_, err := client.ProbeEmbeddings(context.Background(), toolkit, "")
	wantOutdated(t, err, "0")
	if _, err := client.Embedder(toolkit, "m", 4).Embed(context.Background(), ports.EmbedQuery, []string{"x"}); err == nil {
		t.Fatal("the embedding passed")
	}
	if count := versionedGateway.count(toolkitpb.Embeddings_Model_FullMethodName) + versionedGateway.count(toolkitpb.Embeddings_Embed_FullMethodName); count != 0 {
		t.Errorf("%d capability calls sent", count)
	}
	if count := versionedGateway.count(toolkitpb.Toolkit_Info_FullMethodName); count != 2 {
		t.Errorf("Info asked %d times, want 2: an outdated verdict is not kept", count)
	}
}

func TestGatewayWithoutInfoIsOutdated(t *testing.T) {
	versionedGateway := &versioned{info: status.Error(codes.Unimplemented, "unknown method")}
	client, toolkit := startVersioned(t, versionedGateway, true)
	_, err := client.ProbeEmbeddings(context.Background(), toolkit, "")
	wantOutdated(t, err, "0")
	version, err := client.CheckRevision(context.Background(), toolkit)
	wantOutdated(t, err, "0")
	if version != "" {
		t.Errorf("version %q", version)
	}
}

func TestPassingRevisionIsKeptForTheConnection(t *testing.T) {
	versionedGateway := &versioned{revision: 2}
	client, toolkit := startVersioned(t, versionedGateway, true)
	for range 2 {
		if dimensions, err := client.ProbeEmbeddings(context.Background(), toolkit, ""); err != nil || dimensions != 4 {
			t.Fatalf("%d, %v", dimensions, err)
		}
	}
	if count := versionedGateway.count(toolkitpb.Toolkit_Info_FullMethodName); count != 1 {
		t.Errorf("Info asked %d times, want 1", count)
	}
	if version, err := client.CheckRevision(context.Background(), toolkit); err != nil || version != "0.0.0-old" {
		t.Errorf("CheckRevision: %q, %v", version, err)
	}
}

func TestInfoFailureNeitherBlocksNorIsKept(t *testing.T) {
	versionedGateway := &versioned{revision: 1, info: status.Error(codes.Internal, "boom")}
	client, toolkit := startVersioned(t, versionedGateway, true)
	if _, err := client.ProbeEmbeddings(context.Background(), toolkit, ""); err != nil {
		t.Fatalf("the call was blocked: %v", err)
	}
	versionedGateway.set(0, nil)
	_, err := client.ProbeEmbeddings(context.Background(), toolkit, "")
	wantOutdated(t, err, "0")
	if _, err := client.CheckRevision(context.Background(), toolkit); err == nil {
		t.Error("CheckRevision passed an outdated gateway")
	}
	versionedGateway.set(1, status.Error(codes.Internal, "boom"))
	if _, err := client.CheckRevision(context.Background(), toolkit); err == nil || errors.Is(err, wire.ErrOutdated) {
		t.Errorf("CheckRevision: %v, want Info's failure", err)
	}
}

func TestUnknownMethodForgetsThePass(t *testing.T) {
	versionedGateway := &versioned{revision: 1}
	client, toolkit := startVersioned(t, versionedGateway, false)
	_, err := client.ProbeEmbeddings(context.Background(), toolkit, "")
	if code, ok := errcode.As(err); !ok || code.Code != errcode.SettingsProviderUnsupported {
		t.Fatalf("error %v, want settings.provider_unsupported", err)
	}
	versionedGateway.set(0, nil)
	_, err = client.ProbeEmbeddings(context.Background(), toolkit, "")
	wantOutdated(t, err, "0")
}

func TestStreamsAreCheckedToo(t *testing.T) {
	versionedGateway := &versioned{revision: 1}
	client, toolkit := startVersioned(t, versionedGateway, false)
	conn, release, err := toolkitgrpc.Conn(client, toolkit)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	description := &grpc.StreamDesc{ServerStreams: true, ClientStreams: true}
	stream, err := conn.NewStream(context.Background(), description, "/kleia.toolkit.v1.Uploads/Put")
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.RecvMsg(&toolkitpb.InfoResponse{}); status.Code(err) != codes.Unimplemented {
		t.Fatalf("RecvMsg: %v", err)
	}
	versionedGateway.set(0, nil)
	_, err = conn.NewStream(context.Background(), description, "/kleia.toolkit.v1.Uploads/Put")
	wantOutdated(t, wire.FromStatus(context.Background(), "", err), "0")
	if count := versionedGateway.count("/kleia.toolkit.v1.Uploads/Put"); count != 1 {
		t.Errorf("%d streams sent, want 1", count)
	}
}
