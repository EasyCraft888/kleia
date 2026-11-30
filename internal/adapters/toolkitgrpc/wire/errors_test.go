package wire_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/adapters/embedder"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// roundTrip sends err through the wire as a client receives it.
func roundTrip(err error) error {
	return wire.FromStatus(context.Background(), ports.CapabilityEmbedding, wire.ToStatus(err).Err())
}

func TestEverySentinelSurvivesTheWire(t *testing.T) {
	for _, testCase := range []struct {
		err       error
		code      codes.Code
		errorCode errcode.Code
	}{
		{ports.ErrEmbeddingUnauthorized, codes.PermissionDenied, errcode.KnowledgeEmbedderUnauthorized},
		{ports.ErrEmbeddingRateLimited, codes.ResourceExhausted, errcode.KnowledgeEmbedderRateLimited},
		{ports.ErrEmbeddingUnavailable, codes.Unavailable, errcode.KnowledgeEmbedderUnavailable},
		{ports.ErrEmbeddingMismatch, codes.Internal, errcode.KnowledgeEmbedderUnavailable},
	} {
		upstream := fmt.Errorf("embedder: 401 secret body: %w", testCase.err)
		grpcStatus := wire.ToStatus(upstream)
		if grpcStatus.Code() != testCase.code {
			t.Errorf("%v: code %s, want %s", testCase.err, grpcStatus.Code(), testCase.code)
		}
		if message := grpcStatus.Message(); message == "" || strings.Contains(message, "secret body") {
			t.Errorf("%v: message %q leaks the upstream's text", testCase.err, message)
		}
		got := roundTrip(upstream)
		if !errors.Is(got, testCase.err) || embedder.Code(got) != testCase.errorCode {
			t.Errorf("%v: came back as %v (%s)", testCase.err, got, embedder.Code(got))
		}
	}
}

func TestCodedErrorsSurviveTheWire(t *testing.T) {
	refused := errcode.New(errcode.SettingsProviderUnsupported, "id", ports.KleiaToolkit, "capability", "embedding")
	grpcStatus := wire.ToStatus(fmt.Errorf("gateway: %w", refused))
	if grpcStatus.Code() != codes.InvalidArgument {
		t.Errorf("a refused request: %s", grpcStatus.Code())
	}
	got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, grpcStatus.Err())
	coded, ok := errcode.As(got)
	if !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["id"] != ports.KleiaToolkit || coded.Params["capability"] != "embedding" {
		t.Errorf("came back as %v", got)
	}

	// A coded error wrapping a sentinel keeps both.
	noVector := errcode.Wrap(errcode.KnowledgeEmbedderNoVector, ports.ErrEmbeddingMismatch)
	got = roundTrip(noVector)
	if coded, ok := errcode.As(got); !ok || coded.Code != errcode.KnowledgeEmbedderNoVector || !errors.Is(got, ports.ErrEmbeddingMismatch) {
		t.Errorf("coded sentinel came back as %v", got)
	}
}

func TestGatewayErrorsTravelWithTheirCodes(t *testing.T) {
	notConfigured := errcode.Wrap(errcode.SettingsProviderUnsupported, gateway.ErrNotConfigured, "id", ports.KleiaToolkit, "capability", "embedding")
	if grpcStatus := wire.ToStatus(notConfigured); grpcStatus.Code() != codes.Unimplemented {
		t.Errorf("not configured: %s", grpcStatus.Code())
	}
	if coded, ok := errcode.As(roundTrip(notConfigured)); !ok || coded.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("not configured came back as %v", roundTrip(notConfigured))
	}
	for err, want := range map[error]codes.Code{
		gateway.ErrUnauthenticated:                    codes.Unauthenticated,
		context.Canceled:                              codes.Canceled,
		fmt.Errorf("x: %w", context.DeadlineExceeded): codes.DeadlineExceeded,
		errors.New("something else"):                  codes.Internal,
	} {
		if grpcStatus := wire.ToStatus(err); grpcStatus.Code() != want {
			t.Errorf("%v: %s, want %s", err, grpcStatus.Code(), want)
		}
	}
	if wire.ToStatus(nil) != nil || wire.FromStatus(context.Background(), ports.CapabilityEmbedding, nil) != nil {
		t.Error("nil is not nil")
	}
}

// TestTheGatewayKeyRefused: a missing or wrong key comes back as
// settings.provider_unauthorized {id: kleia_toolkit}, whatever the
// capability; an upstream refusing the gateway's own credential keeps its
// sentinel.
func TestTheGatewayKeyRefused(t *testing.T) {
	for _, capability := range []ports.Capability{ports.CapabilityEmbedding, ""} {
		got := wire.FromStatus(context.Background(), capability, wire.ToStatus(fmt.Errorf("auth: %w", gateway.ErrUnauthenticated)).Err())
		if coded, ok := errcode.As(got); !ok || coded.Code != errcode.SettingsProviderUnauthorized || coded.Params["id"] != ports.KleiaToolkit {
			t.Errorf("%q: %v", capability, got)
		}
	}
	upstream := roundTrip(ports.ErrEmbeddingUnauthorized)
	if !errors.Is(upstream, ports.ErrEmbeddingUnauthorized) {
		t.Errorf("upstream refusal: %v", upstream)
	}
	if coded, ok := errcode.As(upstream); ok && coded.Code == errcode.SettingsProviderUnauthorized {
		t.Errorf("upstream refusal taken for the gateway's key: %v", upstream)
	}
}

func TestClientSideFailures(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled := wire.FromStatus(ctx, ports.CapabilityEmbedding, status.Error(codes.Canceled, "x"))
	if !errors.Is(cancelled, context.Canceled) {
		t.Errorf("cancelled: %v", cancelled)
	}
	// Canceled with the caller's context alive: the connection was closed
	// under the call, which is no user's cancel.
	closed := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.Canceled, "grpc: the client connection is closing"))
	if errors.Is(closed, context.Canceled) || !errors.Is(closed, ports.ErrEmbeddingUnavailable) {
		t.Errorf("closed connection: %v", closed)
	}
	late := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.DeadlineExceeded, "x"))
	if !errors.Is(late, ports.ErrEmbeddingUnavailable) || !errors.Is(late, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", late)
	}
	// A transport failure: no ErrorInfo.
	down := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.Unavailable, "connection refused"))
	if !errors.Is(down, ports.ErrEmbeddingUnavailable) || embedder.Code(down) != errcode.KnowledgeEmbedderUnavailable {
		t.Errorf("transport failure: %v", down)
	}
	// Not a status at all.
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, errors.New("dial")); !errors.Is(got, ports.ErrEmbeddingUnavailable) {
		t.Errorf("plain error: %v", got)
	}
	// An unknown service: Unimplemented without ErrorInfo.
	unknown := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, status.Error(codes.Unimplemented, "unknown service"))
	if coded, ok := errcode.As(unknown); !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "embedding" {
		t.Errorf("unknown service: %v", unknown)
	}
	// A call that serves no capability.
	info := wire.FromStatus(context.Background(), "", status.Error(codes.Unavailable, "down"))
	if coded, ok := errcode.As(info); !ok || coded.Code != errcode.SettingsProviderUnreachable || coded.Params["id"] != ports.KleiaToolkit {
		t.Errorf("no capability: %v", info)
	}
}

func TestErrorInfoWithoutReason(t *testing.T) {
	withDetails := func(fields map[string]string) error {
		grpcStatus, err := status.New(codes.Unavailable, "x").WithDetails(&errdetails.ErrorInfo{Domain: wire.Domain, Metadata: fields})
		if err != nil {
			t.Fatal(err)
		}
		return grpcStatus.Err()
	}
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, withDetails(map[string]string{wire.SentinelKey: "embedding.rate_limited"})); !errors.Is(got, ports.ErrEmbeddingRateLimited) {
		t.Errorf("sentinel only: %v", got)
	}
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, withDetails(map[string]string{wire.SentinelKey: "unknown.name"})); !errors.Is(got, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unknown sentinel: %v", got)
	}
	// An ErrorInfo of another domain is ignored.
	grpcStatus, _ := status.New(codes.Unavailable, "x").WithDetails(&errdetails.ErrorInfo{Domain: "other", Reason: "settings.invalid"})
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, grpcStatus.Err()); !errors.Is(got, ports.ErrEmbeddingUnavailable) {
		t.Errorf("other domain: %v", got)
	}
}

func TestOutdatedSurvivesTheWire(t *testing.T) {
	outdated := errcode.Wrap(errcode.SettingsToolkitOutdated, wire.ErrOutdated, "id", ports.KleiaToolkit, "required", "1", "found", "0")
	if grpcStatus := wire.ToStatus(outdated); grpcStatus.Code() != codes.FailedPrecondition {
		t.Errorf("outdated: %s", grpcStatus.Code())
	}
	got := roundTrip(outdated)
	coded, ok := errcode.As(got)
	if !ok || coded.Code != errcode.SettingsToolkitOutdated || !errors.Is(got, wire.ErrOutdated) || coded.Params["found"] != "0" || coded.Params["required"] != "1" {
		t.Errorf("came back as %v", got)
	}
}

func TestUnknownMethod(t *testing.T) {
	notConfigured := errcode.Wrap(errcode.SettingsProviderUnsupported, gateway.ErrNotConfigured, "id", ports.KleiaToolkit, "capability", "embedding")
	for _, testCase := range []struct {
		err  error
		want bool
	}{
		{status.Error(codes.Unimplemented, "unknown service"), true},
		{wire.ToStatus(notConfigured).Err(), false},
		{status.Error(codes.Unavailable, "down"), false},
		{errors.New("not a status"), false},
		{nil, false},
	} {
		if got := wire.UnknownMethod(testCase.err); got != testCase.want {
			t.Errorf("%v: %v, want %v", testCase.err, got, testCase.want)
		}
	}
}
