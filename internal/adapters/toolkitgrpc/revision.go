package toolkitgrpc

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/grpc"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// RequiredAPIRevision is the revision of kleia.toolkit.v1 this client needs
// (ADR 0084, E45-6): a gateway serving a lower one is
// settings.toolkit_outdated, a higher one is accepted. It is the client's
// own, not the gateway's: it moves only after a release, once the gateways
// it needs are out.
const RequiredAPIRevision uint32 = 1

// revisionExempt are the services a call reaches without the revision
// check: what describes the gateway, and its health.
var revisionExempt = []string{
	"/" + toolkitpb.Toolkit_ServiceDesc.ServiceName + "/",
	"/" + healthpb.Health_ServiceDesc.ServiceName + "/",
}

func exemptFromRevision(method string) bool {
	for _, prefix := range revisionExempt {
		if strings.HasPrefix(method, prefix) {
			return true
		}
	}
	return false
}

// unaryRevision is the interceptor of p's connection: every unary
// capability call checks the gateway's revision first (ensureRevision),
// and an answer telling the gateway does not know the method forgets the
// pass.
func (entry *pooled) unaryRevision(ctx context.Context, method string, request, reply any, connection *grpc.ClientConn, invoker grpc.UnaryInvoker, options ...grpc.CallOption) error {
	if exemptFromRevision(method) {
		return invoker(ctx, method, request, reply, connection, options...)
	}
	if err := entry.ensureRevision(ctx, connection); err != nil {
		return err
	}
	err := invoker(ctx, method, request, reply, connection, options...)
	entry.forget(err)
	return err
}

// streamRevision is unaryRevision for the streaming calls: the answers the
// stream receives may forget the pass too.
func (entry *pooled) streamRevision(ctx context.Context, description *grpc.StreamDesc, connection *grpc.ClientConn, method string, streamer grpc.Streamer, options ...grpc.CallOption) (grpc.ClientStream, error) {
	if exemptFromRevision(method) {
		return streamer(ctx, description, connection, method, options...)
	}
	if err := entry.ensureRevision(ctx, connection); err != nil {
		return nil, err
	}
	stream, err := streamer(ctx, description, connection, method, options...)
	if err != nil {
		entry.forget(err)
		return nil, err //nolint:wrapcheck // a gRPC status, decoded by the caller (wire.FromStatus)
	}
	return &revisedStream{ClientStream: stream, entry: entry}, nil
}

type revisedStream struct {
	grpc.ClientStream
	entry *pooled
}

func (stream *revisedStream) RecvMsg(message any) error {
	err := stream.ClientStream.RecvMsg(message)
	stream.entry.forget(err)
	return err //nolint:wrapcheck // a gRPC status, decoded by the caller (wire.FromStatus)
}

// revisionState packs the connection's verdict in one word, so that a
// pass and a reset never cross: bit 0 tells a pass is kept, the other bits
// count the resets. A pass asked before a reset is not stored (the
// CompareAndSwap fails on the new generation).
const revisionPassed = 1

// ensureRevision runs before every capability call on conn (E45-6): a
// pass already kept goes on; otherwise it asks Toolkit.Info. A revision
// below RequiredAPIRevision, or an Info the gateway does not know, is
// settings.toolkit_outdated as a gRPC status, and the call is not sent; a
// pass is kept for the connection, unless it was reset meanwhile; any
// other failure of Info is neither kept nor blocking: the call itself
// tells.
func (entry *pooled) ensureRevision(ctx context.Context, conn *grpc.ClientConn) error {
	state := entry.revision.Load()
	if state&revisionPassed != 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	info, err := infoOf(ctx, conn)
	if outdated := outdatedBy(info, err); outdated != nil {
		return wire.ToStatus(outdated).Err() //nolint:wrapcheck // a gRPC status, decoded by the caller (wire.FromStatus)
	}
	if err == nil {
		entry.revision.CompareAndSwap(state, state|revisionPassed)
	}
	return nil
}

// forget drops the pass when err tells the gateway does not know the
// method called (wire.UnknownMethod), and starts a new generation: the
// next call asks Info again, as a gateway replaced by an older one would
// answer, and a pass asked before is not kept.
func (entry *pooled) forget(err error) {
	if err == nil || !wire.UnknownMethod(err) {
		return
	}
	for {
		state := entry.revision.Load()
		if entry.revision.CompareAndSwap(state, (state&^revisionPassed)+2) {
			return
		}
	}
}

// outdatedBy is what a Toolkit.Info answer (info, err) tells: a revision
// below RequiredAPIRevision, or an Info the gateway does not know (found
// 0), is settings.toolkit_outdated wrapping wire.ErrOutdated; nil
// otherwise (a pass, or another failure of Info).
func outdatedBy(info Info, err error) error {
	switch {
	case wire.UnknownMethod(err):
		return outdatedError(0)
	case err == nil && info.APIRevision < RequiredAPIRevision:
		return outdatedError(info.APIRevision)
	}
	return nil
}

func outdatedError(found uint32) error {
	return fmt.Errorf("toolkit: %w", errcode.Wrap(errcode.SettingsToolkitOutdated, wire.ErrOutdated, "id", ports.KleiaToolkit,
		"required", strconv.FormatUint(uint64(RequiredAPIRevision), 10), "found", strconv.FormatUint(uint64(found), 10)))
}

// CheckRevision tells whether the gateway at toolkit serves the API revision this
// client needs (Client.Info, no key), within a few seconds: its version,
// and settings.toolkit_outdated {id, required, found} when it is older;
// any other failure of Info as Info returns it.
func (client *Client) CheckRevision(ctx context.Context, toolkit ports.ToolkitSettings) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	info, err := client.Info(ctx, toolkit)
	if outdated := outdatedBy(info, err); outdated != nil {
		return info.Version, outdated
	}
	return info.Version, err
}
