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
	for _, c := range []struct {
		err  error
		code codes.Code
		ui   errcode.Code
	}{
		{ports.ErrEmbeddingUnauthorized, codes.PermissionDenied, errcode.KnowledgeEmbedderUnauthorized},
		{ports.ErrEmbeddingRateLimited, codes.ResourceExhausted, errcode.KnowledgeEmbedderRateLimited},
		{ports.ErrEmbeddingUnavailable, codes.Unavailable, errcode.KnowledgeEmbedderUnavailable},
		{ports.ErrEmbeddingMismatch, codes.Internal, errcode.KnowledgeEmbedderUnavailable},
	} {
		upstream := fmt.Errorf("embedder: 401 secret body: %w", c.err)
		st := wire.ToStatus(upstream)
		if st.Code() != c.code {
			t.Errorf("%v: code %s, want %s", c.err, st.Code(), c.code)
		}
		if msg := st.Message(); msg == "" || strings.Contains(msg, "secret body") {
			t.Errorf("%v: message %q leaks the upstream's text", c.err, msg)
		}
		got := roundTrip(upstream)
		if !errors.Is(got, c.err) || embedder.Code(got) != c.ui {
			t.Errorf("%v: came back as %v (%s)", c.err, got, embedder.Code(got))
		}
	}
}

func TestCodedErrorsSurviveTheWire(t *testing.T) {
	refused := errcode.New(errcode.SettingsProviderUnsupported, "id", ports.KleiaToolkit, "capability", "embedding")
	st := wire.ToStatus(fmt.Errorf("gateway: %w", refused))
	if st.Code() != codes.InvalidArgument {
		t.Errorf("a refused request: %s", st.Code())
	}
	got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, st.Err())
	c, ok := errcode.As(got)
	if !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["id"] != ports.KleiaToolkit || c.Params["capability"] != "embedding" {
		t.Errorf("came back as %v", got)
	}

	// A coded error wrapping a sentinel keeps both.
	noVector := errcode.Wrap(errcode.KnowledgeEmbedderNoVector, ports.ErrEmbeddingMismatch)
	got = roundTrip(noVector)
	if c, ok := errcode.As(got); !ok || c.Code != errcode.KnowledgeEmbedderNoVector || !errors.Is(got, ports.ErrEmbeddingMismatch) {
		t.Errorf("coded sentinel came back as %v", got)
	}
}

func TestGatewayErrorsTravelWithTheirCodes(t *testing.T) {
	notConfigured := errcode.Wrap(errcode.SettingsProviderUnsupported, gateway.ErrNotConfigured, "id", ports.KleiaToolkit, "capability", "embedding")
	if st := wire.ToStatus(notConfigured); st.Code() != codes.Unimplemented {
		t.Errorf("not configured: %s", st.Code())
	}
	if c, ok := errcode.As(roundTrip(notConfigured)); !ok || c.Code != errcode.SettingsProviderUnsupported {
		t.Errorf("not configured came back as %v", roundTrip(notConfigured))
	}
	for err, want := range map[error]codes.Code{
		gateway.ErrUnauthenticated:                    codes.Unauthenticated,
		context.Canceled:                              codes.Canceled,
		fmt.Errorf("x: %w", context.DeadlineExceeded): codes.DeadlineExceeded,
		errors.New("something else"):                  codes.Internal,
	} {
		if st := wire.ToStatus(err); st.Code() != want {
			t.Errorf("%v: %s, want %s", err, st.Code(), want)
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
	for _, c := range []ports.Capability{ports.CapabilityEmbedding, ""} {
		got := wire.FromStatus(context.Background(), c, wire.ToStatus(fmt.Errorf("auth: %w", gateway.ErrUnauthenticated)).Err())
		if cd, ok := errcode.As(got); !ok || cd.Code != errcode.SettingsProviderUnauthorized || cd.Params["id"] != ports.KleiaToolkit {
			t.Errorf("%q: %v", c, got)
		}
	}
	upstream := roundTrip(ports.ErrEmbeddingUnauthorized)
	if !errors.Is(upstream, ports.ErrEmbeddingUnauthorized) {
		t.Errorf("upstream refusal: %v", upstream)
	}
	if cd, ok := errcode.As(upstream); ok && cd.Code == errcode.SettingsProviderUnauthorized {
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
	if c, ok := errcode.As(unknown); !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["capability"] != "embedding" {
		t.Errorf("unknown service: %v", unknown)
	}
	// A call that serves no capability.
	info := wire.FromStatus(context.Background(), "", status.Error(codes.Unavailable, "down"))
	if c, ok := errcode.As(info); !ok || c.Code != errcode.SettingsProviderUnreachable || c.Params["id"] != ports.KleiaToolkit {
		t.Errorf("no capability: %v", info)
	}
}

func TestErrorInfoWithoutReason(t *testing.T) {
	withDetails := func(md map[string]string) error {
		st, err := status.New(codes.Unavailable, "x").WithDetails(&errdetails.ErrorInfo{Domain: wire.Domain, Metadata: md})
		if err != nil {
			t.Fatal(err)
		}
		return st.Err()
	}
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, withDetails(map[string]string{wire.SentinelKey: "embedding.rate_limited"})); !errors.Is(got, ports.ErrEmbeddingRateLimited) {
		t.Errorf("sentinel only: %v", got)
	}
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, withDetails(map[string]string{wire.SentinelKey: "unknown.name"})); !errors.Is(got, ports.ErrEmbeddingUnavailable) {
		t.Errorf("unknown sentinel: %v", got)
	}
	// An ErrorInfo of another domain is ignored.
	st, _ := status.New(codes.Unavailable, "x").WithDetails(&errdetails.ErrorInfo{Domain: "other", Reason: "settings.invalid"})
	if got := wire.FromStatus(context.Background(), ports.CapabilityEmbedding, st.Err()); !errors.Is(got, ports.ErrEmbeddingUnavailable) {
		t.Errorf("other domain: %v", got)
	}
}

func TestOutdatedSurvivesTheWire(t *testing.T) {
	outdated := errcode.Wrap(errcode.SettingsToolkitOutdated, wire.ErrOutdated, "id", ports.KleiaToolkit, "required", "1", "found", "0")
	if st := wire.ToStatus(outdated); st.Code() != codes.FailedPrecondition {
		t.Errorf("outdated: %s", st.Code())
	}
	got := roundTrip(outdated)
	c, ok := errcode.As(got)
	if !ok || c.Code != errcode.SettingsToolkitOutdated || !errors.Is(got, wire.ErrOutdated) || c.Params["found"] != "0" || c.Params["required"] != "1" {
		t.Errorf("came back as %v", got)
	}
}

func TestUnknownMethod(t *testing.T) {
	notConfigured := errcode.Wrap(errcode.SettingsProviderUnsupported, gateway.ErrNotConfigured, "id", ports.KleiaToolkit, "capability", "embedding")
	for _, c := range []struct {
		err  error
		want bool
	}{
		{status.Error(codes.Unimplemented, "unknown service"), true},
		{wire.ToStatus(notConfigured).Err(), false},
		{status.Error(codes.Unavailable, "down"), false},
		{errors.New("not a status"), false},
		{nil, false},
	} {
		if got := wire.UnknownMethod(c.err); got != c.want {
			t.Errorf("%v: %v, want %v", c.err, got, c.want)
		}
	}
}
