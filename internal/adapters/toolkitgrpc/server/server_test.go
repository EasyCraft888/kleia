package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/server"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

var key = strings.Repeat("k", 32)

// serve starts the gateway's server on an in-memory listener and returns a
// connection to it.
func serve(t *testing.T, upstreams gateway.Upstreams, ids gateway.Identities, register ...func(*grpc.Server)) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := server.New(gateway.New(gateway.Dependencies{Upstreams: upstreams, Version: "test"}), ids)
	for _, registration := range register {
		registration(grpcServer)
	}
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	conn, err := grpc.NewClient("passthrough:///gateway", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func bearer(token string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+token)
}

func TestExemptMethods(t *testing.T) {
	for method, want := range map[string]bool{
		"/grpc.health.v1.Health/Check":                              true,
		"/grpc.health.v1.Health/Watch":                              true,
		"/grpc.reflection.v1.ServerReflection/ServerReflectionInfo": true,
		"/kleia.toolkit.v1.Toolkit/Info":                            true,
		"/kleia.toolkit.v1.Embeddings/Embed":                        false,
		"/kleia.toolkit.v1.Embeddings/Model":                        false,
		"/kleia.toolkit.v1.Toolkit/InfoMore":                        false,
		"/kleia.toolkit.v1.Toolkit/CheckKey":                        false,
	} {
		if got := server.Exempt(method); got != want {
			t.Errorf("%s: exempt %v, want %v", method, got, want)
		}
	}
}

func TestPresentedKey(t *testing.T) {
	for header, want := range map[string]string{
		"Bearer abc":   "abc",
		"bearer  abc ": "abc",
		"Basic abc":    "",
		"abc":          "",
	} {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", header))
		if got := server.PresentedKey(ctx); got != want {
			t.Errorf("%q: %q, want %q", header, got, want)
		}
	}
	if got := server.PresentedKey(context.Background()); got != "" {
		t.Errorf("no metadata: %q", got)
	}
}

func TestTheKeyGuardsEverythingButHealthAndInfo(t *testing.T) {
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "e", Dimensions: 4})
	conn := serve(t, gateway.Upstreams{Embedder: embedder}, gateway.SingleKey(key))
	embeddings := toolkitpb.NewEmbeddingsClient(conn)
	for name, ctx := range map[string]context.Context{"no key": context.Background(), "a wrong key": bearer("wrong")} {
		if _, err := embeddings.Embed(ctx, &toolkitpb.EmbedRequest{Texts: []string{"x"}}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s: %v", name, err)
		}
	}
	if embedder.Embedded() != 0 {
		t.Error("an unauthenticated call was embedded")
	}
	response, err := embeddings.Embed(bearer(key), &toolkitpb.EmbedRequest{Purpose: toolkitpb.EmbedPurpose_EMBED_PURPOSE_QUERY, Texts: []string{"x", "y"}})
	if err != nil || len(response.GetVectors()) != 2 || len(response.GetVectors()[0].GetValues()) != 4 {
		t.Fatalf("with the key: %v, %v", response, err)
	}
	if calls := embedder.Calls(); calls[0].Purpose != ports.EmbedQuery {
		t.Errorf("purpose %v", calls[0].Purpose)
	}
	health, err := healthpb.NewHealthClient(conn).Check(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil || health.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Errorf("health: %v, %v", health, err)
	}
	info, err := toolkitpb.NewToolkitClient(conn).Info(context.Background(), &toolkitpb.InfoRequest{})
	if err != nil || info.GetServerVersion() != "test" || info.GetApiRevision() != gateway.APIRevision ||
		len(info.GetCapabilities()) != 1 || info.GetCapabilities()[0] != toolkitpb.Capability_CAPABILITY_EMBEDDING {
		t.Errorf("info: %v, %v", info, err)
	}
}

// TestCheckKey: CheckKey is keyed, reaches no upstream and answers
// nothing about the caller.
func TestCheckKey(t *testing.T) {
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "e", Dimensions: 4})
	toolkitClient := toolkitpb.NewToolkitClient(serve(t, gateway.Upstreams{Embedder: embedder}, gateway.SingleKey(key)))
	for name, ctx := range map[string]context.Context{"no key": context.Background(), "a wrong key": bearer("wrong")} {
		if _, err := toolkitClient.CheckKey(ctx, &toolkitpb.CheckKeyRequest{}); status.Code(err) != codes.Unauthenticated {
			t.Errorf("%s: %v", name, err)
		}
	}
	response, err := toolkitClient.CheckKey(bearer(key), &toolkitpb.CheckKeyRequest{})
	if err != nil || proto.Size(response) != 0 {
		t.Errorf("with the key: %v, %v", response, err)
	}
	if len(embedder.Calls()) != 0 {
		t.Error("CheckKey reached the upstream")
	}
	open := toolkitpb.NewToolkitClient(serve(t, gateway.Upstreams{}, gateway.SingleKey("")))
	if _, err := open.CheckKey(context.Background(), &toolkitpb.CheckKeyRequest{}); err != nil {
		t.Errorf("a gateway without a key: %v", err)
	}
}

func TestModelAndRefusals(t *testing.T) {
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "e", Dimensions: 6})
	conn := serve(t, gateway.Upstreams{Embedder: embedder}, gateway.SingleKey(""))
	embeddings := toolkitpb.NewEmbeddingsClient(conn)
	model, err := embeddings.Model(context.Background(), &toolkitpb.ModelRequest{})
	if err != nil || model.GetId() != ports.ToolkitEmbeddingModel || model.GetDimensions() != 6 {
		t.Fatalf("model: %v, %v", model, err)
	}
	if _, err := embeddings.Embed(context.Background(), &toolkitpb.EmbedRequest{Model: "other", Texts: []string{"x"}}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("another model: %v", err)
	}
	none := toolkitpb.NewEmbeddingsClient(serve(t, gateway.Upstreams{}, gateway.SingleKey("")))
	if _, err := none.Embed(context.Background(), &toolkitpb.EmbedRequest{Texts: []string{"x"}}); status.Code(err) != codes.Unimplemented {
		t.Errorf("not configured: %v", err)
	}
	if _, err := none.Model(context.Background(), &toolkitpb.ModelRequest{}); status.Code(err) != codes.Unimplemented {
		t.Errorf("not configured model: %v", err)
	}
}

// guarded is a server stream of a keyed service (later tickets add Jobs.Watch):
// it answers the caller's identity.
func guarded(grpcServer *grpc.Server) {
	grpcServer.RegisterService(&grpc.ServiceDesc{
		ServiceName: "test.Guarded",
		HandlerType: (*any)(nil),
		Streams: []grpc.StreamDesc{{StreamName: "Watch", ServerStreams: true, Handler: func(_ any, stream grpc.ServerStream) error {
			id, _ := gateway.IdentityFrom(stream.Context())
			return stream.SendMsg(&toolkitpb.InfoResponse{ServerVersion: string(id)})
		}}},
	}, struct{}{})
}

func watch(ctx context.Context, conn *grpc.ClientConn) (*toolkitpb.InfoResponse, error) {
	stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ServerStreams: true}, "/test.Guarded/Watch")
	if err != nil {
		return nil, err
	}
	if err := stream.SendMsg(&toolkitpb.InfoRequest{}); err != nil {
		return nil, err
	}
	if err := stream.CloseSend(); err != nil {
		return nil, err
	}
	var out toolkitpb.InfoResponse
	return &out, stream.RecvMsg(&out)
}

func TestStreamsAreGuardedToo(t *testing.T) {
	conn := serve(t, gateway.Upstreams{}, gateway.SingleKey(key), guarded)
	if _, err := watch(context.Background(), conn); status.Code(err) != codes.Unauthenticated {
		t.Errorf("no key: %v", err)
	}
	got, err := watch(bearer(key), conn)
	if err != nil || got.GetServerVersion() != string(gateway.DefaultIdentity) {
		t.Errorf("with the key: %v, %v", got, err)
	}
	// The health Watch stream needs no key.
	watch, err := healthpb.NewHealthClient(conn).Watch(context.Background(), &healthpb.HealthCheckRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if response, err := watch.Recv(); err != nil || response.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		t.Errorf("watch: %v, %v", response, err)
	}
}

func TestCallsAreLoggedWithoutContent(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	embedder := embeddertest.New(ports.EmbeddingModel{ID: "e", Dimensions: 4})
	conn := serve(t, gateway.Upstreams{Embedder: embedder}, gateway.SingleKey(key))
	if _, err := toolkitpb.NewEmbeddingsClient(conn).Embed(bearer(key), &toolkitpb.EmbedRequest{Texts: []string{"confidential budget"}}); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	for _, want := range []string{`"method":"/kleia.toolkit.v1.Embeddings/Embed"`, `"code":"OK"`, `"identity":"default"`, `"duration_ms"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log %s lacks %s", out, want)
		}
	}
	if strings.Contains(out, "confidential") || strings.Contains(out, key) {
		t.Errorf("log leaks content: %s", out)
	}
}
