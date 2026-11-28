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
	lis *bufconn.Listener
	srv *grpc.Server
}

// Listen starts a server whose services register adds, with opts.
func Listen(register func(*grpc.Server), opts ...grpc.ServerOption) *Server {
	s := &Server{lis: bufconn.Listen(1 << 20), srv: grpc.NewServer(opts...)}
	register(s.srv)
	go func() { _ = s.srv.Serve(s.lis) }()
	return s
}

// DialOptions are the options that make a client reach the server,
// whatever the address it is given.
func (s *Server) DialOptions() []grpc.DialOption {
	return []grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
		return s.lis.DialContext(ctx)
	})}
}

// Close stops the server: its connections close and a new one fails, as on
// a server that is down.
func (s *Server) Close() error {
	s.srv.Stop()
	return nil
}

// Handler answers one call: method is its full name
// ("/qdrant.Points/Query"), req its request. A nil answer with no error is
// the method's empty response.
type Handler func(ctx context.Context, method string, req proto.Message) (proto.Message, error)

// Stub starts a server whose every call of Qdrant's Qdrant, Collections
// and Points services is answered by h.
func Stub(h Handler) *Server {
	return Listen(func(s *grpc.Server) {
		pb.RegisterQdrantServer(s, pb.UnimplementedQdrantServer{})
		pb.RegisterCollectionsServer(s, pb.UnimplementedCollectionsServer{})
		pb.RegisterPointsServer(s, pb.UnimplementedPointsServer{})
	}, grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		in, _ := req.(proto.Message)
		out, err := h(ctx, info.FullMethod, in)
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
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(service))
	if err != nil {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: service %q: %v", service, err)
	}
	sd, ok := d.(protoreflect.ServiceDescriptor)
	if !ok {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: %q is no service", service)
	}
	md := sd.Methods().ByName(protoreflect.Name(name))
	if md == nil {
		return nil, status.Errorf(codes.Unimplemented, "qdranttest: method %q", method)
	}
	t, err := protoregistry.GlobalTypes.FindMessageByName(md.Output().FullName())
	if err != nil {
		return nil, fmt.Errorf("qdranttest: response of %q: %w", method, err)
	}
	return t.New().Interface(), nil
}

// APIKey is the api-key metadata of an incoming call, "" when it has none.
func APIKey(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	if v := md.Get("api-key"); len(v) > 0 {
		return v[0]
	}
	return ""
}
