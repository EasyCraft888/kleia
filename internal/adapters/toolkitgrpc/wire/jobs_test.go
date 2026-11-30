package wire_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

func TestJobSentinelsSurviveTheWire(t *testing.T) {
	for _, testCase := range []struct {
		err  error
		code codes.Code
	}{
		{gateway.ErrQueueFull, codes.ResourceExhausted},
		{gateway.ErrUploadBudget, codes.ResourceExhausted},
		{gateway.ErrUploadChecksum, codes.InvalidArgument},
		{gateway.ErrUploadNotFound, codes.NotFound},
		{gateway.ErrUploadIncomplete, codes.FailedPrecondition},
		{gateway.ErrUploadOffset, codes.FailedPrecondition},
		{gateway.ErrInvalidUpload, codes.InvalidArgument},
		{gateway.ErrChunkTooLarge, codes.InvalidArgument},
		{gateway.ErrJobNotFound, codes.NotFound},
		{gateway.ErrJobExists, codes.AlreadyExists},
		{gateway.ErrJobLost, codes.Aborted},
		{gateway.ErrInvalidJobID, codes.InvalidArgument},
		{gateway.ErrInvalidTransition, codes.FailedPrecondition},
		{ports.ErrDocumentEncrypted, codes.FailedPrecondition},
		{ports.ErrDocumentUnreadable, codes.InvalidArgument},
	} {
		grpcStatus := wire.ToStatus(fmt.Errorf("gateway: %w", testCase.err))
		if grpcStatus.Code() != testCase.code {
			t.Errorf("%v: code %s, want %s", testCase.err, grpcStatus.Code(), testCase.code)
		}
		if got := wire.FromStatus(context.Background(), ports.CapabilityDocumentAnalysis, grpcStatus.Err()); !errors.Is(got, testCase.err) {
			t.Errorf("%v came back as %v", testCase.err, got)
		}
	}
}

func TestBusyTravelsCodedWithItsSentinel(t *testing.T) {
	busy := errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrQueueFull, "id", ports.KleiaToolkit)
	got := wire.FromStatus(context.Background(), ports.CapabilityDocumentAnalysis, wire.ToStatus(busy).Err())
	coded, ok := errcode.As(got)
	if !ok || coded.Code != errcode.SettingsProviderBusy || coded.Params["id"] != ports.KleiaToolkit || !errors.Is(got, gateway.ErrQueueFull) {
		t.Errorf("busy came back as %v", got)
	}
}

func TestRegistryNamesTheSentinels(t *testing.T) {
	registry := wire.Registry{}
	if name := registry.Name(fmt.Errorf("x: %w", ports.ErrDocumentUnreadable)); name != "document.unreadable" {
		t.Errorf("name %q", name)
	}
	if name := registry.Name(errors.New("plain")); name != "" {
		t.Errorf("a plain error named %q", name)
	}
	if err, ok := registry.Sentinel("toolkit.job_lost"); !ok || !errors.Is(err, gateway.ErrJobLost) {
		t.Errorf("sentinel %v, %v", err, ok)
	}
	if _, ok := registry.Sentinel("nope"); ok {
		t.Error("an unknown name")
	}
}

func TestExtractedTextRoundTrip(t *testing.T) {
	text := ports.ExtractedText{Pages: []string{"a", ""}, Chapters: []ports.ExtractedChapter{{Title: "T", Text: "x"}}, Text: "all"}
	got := wire.ExtractedTextFromProto(wire.ExtractedTextToProto(text))
	if fmt.Sprint(got) != fmt.Sprint(text) {
		t.Errorf("got %+v, want %+v", got, text)
	}
}

func TestUpdatesToProto(t *testing.T) {
	response := wire.UpdateToProto(gateway.Update{Cursor: "1-0", State: gateway.JobQueued, QueuePosition: 2, Elapsed: time.Second})
	if response.GetCursor() != "1-0" || response.GetProgress().GetState() != toolkitpb.JobState_JOB_STATE_QUEUED ||
		response.GetProgress().GetQueuePosition() != 2 || response.GetProgress().GetElapsed().AsDuration() != time.Second {
		t.Errorf("progress %v", response)
	}
	if response := wire.UpdateToProto(gateway.Update{Result: &ports.ExtractedText{Text: "t"}}); response.GetDocument().GetText() != "t" {
		t.Errorf("document %v", response)
	}
	response = wire.UpdateToProto(gateway.Update{Error: fmt.Errorf("x: %w", context.Canceled)})
	if codes.Code(response.GetError().GetCode()) != codes.Canceled { //nolint:gosec // a gRPC code
		t.Errorf("error %v", response)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel() // the caller gave up: its job's Canceled is its own
	if got := wire.FromStatus(cancelled, ports.CapabilityDocumentAnalysis, status.ErrorProto(response.GetError())); !errors.Is(got, context.Canceled) {
		t.Errorf("came back as %v", got)
	}
}
