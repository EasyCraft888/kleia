// Package qdranttest serves Qdrant's gRPC API on an in-memory listener, for
// the tests of the Qdrant index and of what opens it: no port is opened,
// and the index reaches the server through the dial options of Server.
package qdranttest

import (
	"context"
	"fmt"
	"net"
	"strings"

	pb "github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// URL is the address of every Server: a name that never resolves, so that
// an index opened without the server's dial options fails instead of
// reaching a real Qdrant.
const URL = "http://qdrant.invalid:6334"

// Server is a gRPC server on an in-memory listener.
type Server struct {
	listener   *bufconn.Listener
	grpcServer *grpc.Server
}

// Listen starts a server whose services register adds, with options.
func Listen(register func(*grpc.Server), options ...grpc.ServerOption) *Server {
	server := &Server{listener: bufconn.Listen(1 << 20), grpcServer: grpc.NewServer(options...)}
	register(server.grpcServer)
	go func() { _ = server.grpcServer.Serve(server.listener) }()
	return server
}

// DialOptions are the options that make a client reach the server,
// whatever the address it is given.
func (server *Server) DialOptions() []grpc.DialOption {
	return []grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return server.listener.DialContext(ctx)
	})}
}

// Close stops the server: its connections close and a new one fails, as on
// a server that is down.
func (server *Server) Close() error {
	server.grpcServer.Stop()
	return nil
}

// Handler answers one call: method is its full name
// ("/qdrant.Points/Query"), request its request. A nil answer with no error is
// the method's empty response.
type Handler func(ctx context.Context, method string, request proto.Message) (proto.Message, error)

// Stub starts a server whose every call of Qdrant's Qdrant, Collections
// and Points services is answered by handler.
func Stub(handler Handler) *Server {
	return Listen(func(grpcServer *grpc.Server) {
		pb.RegisterQdrantServer(grpcServer, pb.UnimplementedQdrantServer{})
		pb.RegisterCollectionsServer(grpcServer, pb.UnimplementedCollectionsServer{})
		pb.RegisterPointsServer(grpcServer, pb.UnimplementedPointsServer{})
	}, grpc.UnaryInterceptor(func(ctx context.Context, request any, info *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		message, _ := request.(proto.Message)
		out, err := handler(ctx, info.FullMethod, message)
		if err != nil || out != nil {
			return out, err
		}
		return Empty(info.FullMethod)
	}))
}

// Empty is the empty response of a method, by its full name.
func Empty(method string) (proto.Message, error) {
	service, name, ok := strings.Cut(strings.TrimPrefix(method, "/"), "/")
	if !ok {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: method %q", method)
	}
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service))
	if err != nil {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: service %q: %v", service, err)
	}
	serviceDescriptor, ok := descriptor.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: %q is no service", service)
	}
	methodDescriptor := serviceDescriptor.Methods().ByName(protoreflect.Name(name))
	if methodDescriptor == nil {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: method %q", method)
	}
	messageType, err := protoregistry.GlobalTypes.FindMessageByName(methodDescriptor.Output().FullName())
	if err != nil {
		return nil, fmt.Errorf("qdranttest: response of %q: %w", method, err)
	}
	return messageType.New().Interface(), nil
}

// APIKey is the api-key metadata of an incoming call, "" when it has none.
func APIKey(ctx context.Context) string {
	incoming, _ := metadata.FromIncomingContext(ctx)
	if keys := incoming.Get("api-key"); len(keys) > 0 {
		return keys[0]
	}
	return ""
}
