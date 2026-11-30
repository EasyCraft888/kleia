package toolkitgrpc

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// resetDuringInfo answers Info with a passing revision, after running
// during: a reset that lands while Info is in flight.
type resetDuringInfo struct {
	toolkitpb.UnimplementedToolkitServer
	during func()
}

func (fake resetDuringInfo) Info(context.Context, *toolkitpb.InfoRequest) (*toolkitpb.InfoResponse, error) {
	fake.during()
	return &toolkitpb.InfoResponse{ApiRevision: RequiredAPIRevision}, nil
}

// infoServer is a connection to an in-memory gateway answering Info with
// a passing revision after during.
func infoServer(t *testing.T, during func()) *grpc.ClientConn {
	t.Helper()
	grpcServer := grpc.NewServer()
	toolkitpb.RegisterToolkitServer(grpcServer, resetDuringInfo{during: during})
	listener := bufconn.Listen(1 << 20)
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

func TestPassAskedBeforeAResetIsNotKept(t *testing.T) {
	entry := &pooled{}
	conn := infoServer(t, func() { entry.forget(status.Error(codes.Unimplemented, "unknown service")) })
	if err := entry.ensureRevision(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	if entry.revision.Load()&revisionPassed != 0 {
		t.Error("a pass asked before a reset was kept")
	}
	entry.forget(nil)
	if err := entry.ensureRevision(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	// The second Info resets again while in flight: still not kept.
	if entry.revision.Load()&revisionPassed != 0 {
		t.Error("kept")
	}
}

func TestPassIsKeptWithoutAReset(t *testing.T) {
	entry := &pooled{}
	conn := infoServer(t, func() {})
	if err := entry.ensureRevision(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	if entry.revision.Load()&revisionPassed == 0 {
		t.Error("a pass was not kept")
	}
}
