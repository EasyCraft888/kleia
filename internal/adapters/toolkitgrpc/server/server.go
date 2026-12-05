// Package server is the toolkit gateway's inbound adapter (ADR 0084): the
// gRPC services of kleia.toolkit.v1, grpc.health.v1 and server reflection,
// which only translate between the wire and internal/gateway. Its
// interceptors resolve the caller's identity from the "authorization:
// Bearer <key>" metadata and log every call, without content.
package server

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// MaxSendMsgSize bounds an answer of the gateway.
const MaxSendMsgSize = wire.MaxMessageSize

// MaxRecvMsgSize bounds a request: an upload's chunk (8 MiB) and its
// framing, over gRPC's 4 MiB default.
const MaxRecvMsgSize = 9 << 20

// maxDimensions bounds the size of a vector the gateway reports.
const maxDimensions = 1 << 20

// exempt are the methods (or, ending in "/", the services) a caller reaches
// without a key: health, Toolkit.Info and reflection describe the gateway
// and carry no user data.
var exempt = []string{
	"/grpc.health.v1.Health/",
	"/grpc.reflection.v1.ServerReflection/",
	"/grpc.reflection.v1alpha.ServerReflection/",
	toolkitpb.Toolkit_Info_FullMethodName,
}

// Exempt tells whether method is reached without a key.
func Exempt(method string) bool {
	for _, exemption := range exempt {
		if method == exemption || (strings.HasSuffix(exemption, "/") && strings.HasPrefix(method, exemption)) {
			return true
		}
	}
	return false
}

// New returns the gateway's gRPC server: every service is registered here.
// extra are added to its options (the tests record the calls with them).
func New(toolkitGateway *gateway.Gateway, ids gateway.Identities, extra ...grpc.ServerOption) *grpc.Server {
	options := append([]grpc.ServerOption{
		grpc.MaxSendMsgSize(MaxSendMsgSize),
		grpc.MaxRecvMsgSize(MaxRecvMsgSize),
		grpc.ChainUnaryInterceptor(unary(ids)),
		grpc.ChainStreamInterceptor(stream(ids)),
	}, extra...)
	grpcServer := grpc.NewServer(options...)
	toolkitpb.RegisterToolkitServer(grpcServer, toolkitService{gateway: toolkitGateway})
	toolkitpb.RegisterEmbeddingsServer(grpcServer, embeddingsService{gateway: toolkitGateway})
	toolkitpb.RegisterIndexServer(grpcServer, indexService{gateway: toolkitGateway})
	toolkitpb.RegisterUploadsServer(grpcServer, uploadsService{gateway: toolkitGateway})
	toolkitpb.RegisterJobsServer(grpcServer, jobsService{gateway: toolkitGateway})
	toolkitpb.RegisterDocumentsServer(grpcServer, documentsService{gateway: toolkitGateway})
	toolkitpb.RegisterTranscriptionServer(grpcServer, transcriptionService{gateway: toolkitGateway})
	toolkitpb.RegisterLightModelServer(grpcServer, lightModelService{gateway: toolkitGateway})
	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)
	reflection.Register(grpcServer)
	return grpcServer
}

// PresentedKey is the key of an "authorization: Bearer <key>" metadata, ""
// when there is none or it is not a bearer.
func PresentedKey(ctx context.Context) string {
	incoming, _ := metadata.FromIncomingContext(ctx)
	for _, header := range incoming.Get("authorization") {
		scheme, key, ok := strings.Cut(strings.TrimSpace(header), " ")
		if ok && strings.EqualFold(scheme, "bearer") {
			return strings.TrimSpace(key)
		}
	}
	return ""
}

// authenticate resolves the caller of method into ctx's identity.
func authenticate(ctx context.Context, ids gateway.Identities, method string) (context.Context, error) {
	if Exempt(method) {
		return ctx, nil
	}
	id, err := ids.Resolve(ctx, PresentedKey(ctx))
	if err != nil {
		return ctx, failure(err)
	}
	return gateway.WithIdentity(ctx, id), nil
}

// unary authenticates a call, runs it and logs it.
func unary(ids gateway.Identities) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, request any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		start := time.Now()
		ctx, err := authenticate(ctx, ids, info.FullMethod)
		var response any
		if err == nil {
			response, err = next(ctx, request)
		}
		logCall(ctx, info.FullMethod, start, err)
		return response, err
	}
}

// stream authenticates a stream, runs it and logs it.
func stream(ids gateway.Identities) grpc.StreamServerInterceptor {
	return func(service any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
		start := time.Now()
		ctx, err := authenticate(stream.Context(), ids, info.FullMethod)
		if err == nil {
			err = next(service, identified{ServerStream: stream, ctx: ctx})
		}
		logCall(ctx, info.FullMethod, start, err)
		return err
	}
}

// identified is a stream whose context carries the caller's identity.
type identified struct {
	grpc.ServerStream
	ctx context.Context
}

func (stream identified) Context() context.Context { return stream.ctx }

// logCall writes one line per call: the method, the gRPC code, the
// duration and the identity, never a text nor a key.
func logCall(ctx context.Context, method string, start time.Time, err error) {
	id, _ := gateway.IdentityFrom(ctx)
	slog.Info("toolkit call", "method", method, "code", status.Code(err).String(),
		"duration_ms", time.Since(start).Milliseconds(), "identity", string(id))
}

// failure is err as a handler returns it, a gRPC status.
func failure(err error) error {
	return wire.ToStatus(err).Err() //nolint:wrapcheck // a gRPC status travels as is
}

// toolkitService is kleia.toolkit.v1.Toolkit.
type toolkitService struct {
	toolkitpb.UnimplementedToolkitServer
	gateway *gateway.Gateway
}

func (service toolkitService) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	i := service.gateway.Info()
	return &toolkitpb.InfoResponse{
		ServerVersion: i.Version, ApiRevision: i.APIRevision, Capabilities: wire.CapabilitiesToProto(i.Capabilities),
	}, nil
}

// CheckKey answers once the interceptor accepted the caller's key: it
// reaches no upstream and tells nothing about the caller (E45-2).
func (toolkitService) CheckKey(context.Context, *toolkitpb.CheckKeyRequest) (*toolkitpb.CheckKeyResponse, error) {
	return &toolkitpb.CheckKeyResponse{}, nil
}

// embeddingsService is kleia.toolkit.v1.Embeddings.
type embeddingsService struct {
	toolkitpb.UnimplementedEmbeddingsServer
	gateway *gateway.Gateway
}

func (service embeddingsService) Embed(ctx context.Context, request *toolkitpb.EmbedRequest) (*toolkitpb.EmbedResponse, error) {
	vectors, err := service.gateway.Embed(ctx, request.GetModel(), wire.PurposeFromProto(request.GetPurpose()), request.GetTexts())
	if err != nil {
		return nil, failure(err)
	}
	return &toolkitpb.EmbedResponse{Vectors: wire.VectorsToProto(vectors)}, nil
}

func (service embeddingsService) Model(ctx context.Context, _ *toolkitpb.ModelRequest) (*toolkitpb.ModelResponse, error) {
	model, err := service.gateway.EmbeddingModel(ctx)
	if err != nil {
		return nil, failure(err)
	}
	if model.Dimensions > maxDimensions {
		return nil, failure(fmt.Errorf("server: %d dimensions: %w", model.Dimensions, ports.ErrEmbeddingMismatch))
	}
	return &toolkitpb.ModelResponse{Id: model.ID, Dimensions: int32(model.Dimensions)}, nil //nolint:gosec // bounded above
}

// lightModelService is kleia.toolkit.v1.LightModel (ADR 0098).
type lightModelService struct {
	toolkitpb.UnimplementedLightModelServer
	gateway *gateway.Gateway
}

func (service lightModelService) Complete(ctx context.Context, request *toolkitpb.LightModelCompleteRequest) (*toolkitpb.LightModelCompleteResponse, error) {
	answer, err := service.gateway.CompleteLight(ctx, wire.LightRequestFromProto(request))
	if err != nil {
		return nil, failure(err)
	}
	return wire.LightAnswerToProto(answer), nil
}
