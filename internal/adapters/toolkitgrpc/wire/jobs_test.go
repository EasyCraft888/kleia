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
	for _, c := range []struct {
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
		st := wire.ToStatus(fmt.Errorf("gateway: %w", c.err))
		if st.Code() != c.code {
			t.Errorf("%v: code %s, want %s", c.err, st.Code(), c.code)
		}
		if got := wire.FromStatus(context.Background(), ports.CapabilityDocumentAnalysis, st.Err()); !errors.Is(got, c.err) {
			t.Errorf("%v came back as %v", c.err, got)
		}
	}
}

func TestBusyTravelsCodedWithItsSentinel(t *testing.T) {
	busy := errcode.Wrap(errcode.SettingsProviderBusy, gateway.ErrQueueFull, "id", ports.KleiaToolkit)
	got := wire.FromStatus(context.Background(), ports.CapabilityDocumentAnalysis, wire.ToStatus(busy).Err())
	c, ok := errcode.As(got)
	if !ok || c.Code != errcode.SettingsProviderBusy || c.Params["id"] != ports.KleiaToolkit || !errors.Is(got, gateway.ErrQueueFull) {
		t.Errorf("busy came back as %v", got)
	}
}

func TestRegistryNamesTheSentinels(t *testing.T) {
	r := wire.Registry{}
	if name := r.Name(fmt.Errorf("x: %w", ports.ErrDocumentUnreadable)); name != "document.unreadable" {
		t.Errorf("name %q", name)
	}
	if name := r.Name(errors.New("plain")); name != "" {
		t.Errorf("a plain error named %q", name)
	}
	if err, ok := r.Sentinel("toolkit.job_lost"); !ok || !errors.Is(err, gateway.ErrJobLost) {
		t.Errorf("sentinel %v, %v", err, ok)
	}
	if _, ok := r.Sentinel("nope"); ok {
		t.Error("an unknown name")
	}
}

func TestExtractedTextRoundTrip(t *testing.T) {
	in := ports.ExtractedText{Pages: []string{"a", ""}, Chapters: []ports.ExtractedChapter{{Title: "T", Text: "x"}}, Text: "all"}
	got := wire.ExtractedTextFromProto(wire.ExtractedTextToProto(in))
	if fmt.Sprint(got) != fmt.Sprint(in) {
		t.Errorf("got %+v, want %+v", got, in)
	}
}

func TestUpdatesToProto(t *testing.T) {
	p := wire.UpdateToProto(gateway.Update{Cursor: "1-0", State: gateway.JobQueued, QueuePosition: 2, Elapsed: time.Second})
	if p.GetCursor() != "1-0" || p.GetProgress().GetState() != toolkitpb.JobState_JOB_STATE_QUEUED ||
		p.GetProgress().GetQueuePosition() != 2 || p.GetProgress().GetElapsed().AsDuration() != time.Second {
		t.Errorf("progress %v", p)
	}
	if p := wire.UpdateToProto(gateway.Update{Result: &ports.ExtractedText{Text: "t"}}); p.GetDocument().GetText() != "t" {
		t.Errorf("document %v", p)
	}
	p = wire.UpdateToProto(gateway.Update{Error: fmt.Errorf("x: %w", context.Canceled)})
	if codes.Code(p.GetError().GetCode()) != codes.Canceled { //nolint:gosec // a gRPC code
		t.Errorf("error %v", p)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel() // the caller gave up: its job's Canceled is its own
	if got := wire.FromStatus(cancelled, ports.CapabilityDocumentAnalysis, status.ErrorProto(p.GetError())); !errors.Is(got, context.Canceled) {
		t.Errorf("came back as %v", got)
	}
}
