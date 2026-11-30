package wire_test

import (
	"context"
	"errors"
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

func TestATranscriptCrossesTheWire(t *testing.T) {
	transcript := ports.Transcript{Language: "fr", Duration: 6 * time.Second, Decoder: "d", Provider: "kleia_toolkit",
		Segments: []ports.TranscriptSegment{{Start: 1500 * time.Millisecond, End: 3 * time.Second, Text: "Bonjour"}}}
	response := wire.UpdateToProto(gateway.Update{Cursor: "c", Transcript: &transcript})
	got := wire.TranscriptFromProto(response.GetTranscript())
	if got.Provider != "" || got.Language != "fr" || got.Duration != 6*time.Second || got.Decoder != "d" ||
		len(got.Segments) != 1 || got.Segments[0] != transcript.Segments[0] {
		t.Errorf("got %+v", got)
	}
}

func TestUploadPurposes(t *testing.T) {
	for purpose, want := range map[toolkitpb.UploadPurpose]gateway.UploadPurpose{
		toolkitpb.UploadPurpose_UPLOAD_PURPOSE_DOCUMENT:    gateway.PurposeDocument,
		toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO:       gateway.PurposeAudio,
		toolkitpb.UploadPurpose_UPLOAD_PURPOSE_UNSPECIFIED: "",
	} {
		if got := wire.UploadPurposeFromProto(purpose); got != want {
			t.Errorf("%s: %q, want %q", purpose, got, want)
		}
	}
}

func TestTheTranscriptionSentinelsCrossTheWire(t *testing.T) {
	for _, testCase := range []struct {
		err  error
		code codes.Code
	}{
		{ports.ErrTranscriberUnavailable, codes.Unavailable},
		{ports.ErrAudioUnreadable, codes.InvalidArgument},
		{ports.ErrLanguageUnsupported, codes.InvalidArgument},
		{ports.ErrAudioTooLong, codes.InvalidArgument},
		{gateway.ErrUploadPurpose, codes.FailedPrecondition},
	} {
		grpcStatus := wire.ToStatus(testCase.err)
		if grpcStatus.Code() != testCase.code {
			t.Errorf("%v travels as %s, want %s", testCase.err, grpcStatus.Code(), testCase.code)
		}
		back := wire.FromStatus(context.Background(), ports.CapabilityTranscription, grpcStatus.Err())
		if !errors.Is(back, testCase.err) {
			t.Errorf("%v came back as %v", testCase.err, back)
		}
		if _, coded := errcode.As(back); coded {
			t.Errorf("%v came back coded: %v", testCase.err, back)
		}
	}
	// A transport failure is the transcriber unavailable.
	if err := wire.FromStatus(context.Background(), ports.CapabilityTranscription, status.Error(codes.Unavailable, "down")); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("a transport failure: %v", err)
	}
}
