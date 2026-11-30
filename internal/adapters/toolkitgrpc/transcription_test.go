package toolkitgrpc_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc/wire"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/pkg/toolkitpb"
)

// transcribing is the scripted gateway with a Transcription service: it
// keeps what Begin and Submit carried.
type transcribing struct {
	*scripted
	toolkitpb.UnimplementedTranscriptionServer

	mu        sync.Mutex
	purpose   toolkitpb.UploadPurpose
	submitted *toolkitpb.TranscriptionSubmitRequest
	refuse    error
}

func (script *transcribing) Begin(ctx context.Context, request *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	script.mu.Lock()
	script.purpose = request.GetPurpose()
	script.mu.Unlock()
	return script.scripted.Begin(ctx, request)
}

func (script *transcribing) Submit(_ context.Context, request *toolkitpb.TranscriptionSubmitRequest) (*toolkitpb.TranscriptionSubmitResponse, error) {
	script.called("Submit")
	script.mu.Lock()
	defer script.mu.Unlock()
	script.submitted = request
	if script.refuse != nil {
		return nil, script.refuse
	}
	return &toolkitpb.TranscriptionSubmitResponse{}, nil
}

func transcriptOutcome(stream toolkitpb.Jobs_WatchServer) error {
	return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Transcript{Transcript: &toolkitpb.Transcript{
		Language: "fr", Duration: durationpb.New(6 * time.Second),
		Segments: []*toolkitpb.Transcript_Segment{{Start: durationpb.New(0), End: durationpb.New(6 * time.Second), Text: "Bonjour"}},
	}}})
}

// sender is the transcription sender of a client reaching script.
func sender(t *testing.T, script *transcribing) remotetranscriber.Sender {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	toolkitpb.RegisterToolkitServer(grpcServer, script)
	toolkitpb.RegisterUploadsServer(grpcServer, script)
	toolkitpb.RegisterTranscriptionServer(grpcServer, script)
	toolkitpb.RegisterJobsServer(grpcServer, script)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	client := toolkitgrpc.New(toolkitgrpc.Options{Jobs: fast, Dialer: func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }})
	t.Cleanup(func() { _ = client.Close() })
	return client.TranscriptionSender(ports.ToolkitSettings{}, "Systran/faster-whisper-small")
}

var flacPiece = []remotetranscriber.Piece{{Data: []byte("fLaC sound"), Format: "flac", Duration: 6 * time.Second}}

func TestARecordingIsTranscribedThroughAJob(t *testing.T) {
	script := &transcribing{scripted: &scripted{}}
	script.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return transcriptOutcome(stream)
	}
	var progress []int
	transcript, err := sender(t, script).Send(context.Background(), flacPiece,
		ports.TranscribeRequest{Language: " FR ", MaxDuration: time.Hour}, func(percent int) { progress = append(progress, percent) })
	if err != nil || transcript.Text() != "Bonjour" || transcript.Duration != 6*time.Second || transcript.Provider != "" {
		t.Fatalf("%+v, %v", transcript, err)
	}
	if script.purpose != toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO {
		t.Errorf("purpose %s", script.purpose)
	}
	if script.submitted.GetLanguage() != "fr" || script.submitted.GetModel() != "Systran/faster-whisper-small" || script.submitted.GetMaxDuration().AsDuration() != time.Hour {
		t.Errorf("submitted %+v", script.submitted)
	}
	if len(progress) != 2 || progress[0] != 0 || progress[1] != 100 {
		t.Errorf("progress %v", progress)
	}
	if script.count("Ack") != 1 {
		t.Errorf("calls %v", script.calls)
	}
}

func TestTheSenderTakesOnePiece(t *testing.T) {
	script := &transcribing{scripted: &scripted{}}
	two := append(append([]remotetranscriber.Piece(nil), flacPiece...), flacPiece...)
	if _, err := sender(t, script).Send(context.Background(), two, ports.TranscribeRequest{}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("two pieces: %v", err)
	}
	if script.count("Begin") != 0 {
		t.Error("two pieces were uploaded")
	}
}

func TestTheTranscriptionCapIsTwiceTheDuration(t *testing.T) {
	script := &transcribing{scripted: &scripted{}}
	script.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		<-stream.Context().Done()
		return nil
	}
	start := time.Now()
	_, err := sender(t, script).Send(context.Background(), flacPiece, ports.TranscribeRequest{MaxDuration: 50 * time.Millisecond}, nil)
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.SettingsProviderTimeout || coded.Params["capability"] != "transcription" || coded.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("past the cap: %v", err)
	}
	if !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("the timeout is not the transcriber's: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("waited %s", elapsed)
	}
	if script.count("Cancel") != 1 {
		t.Errorf("calls %v", script.calls)
	}
}

func TestTranscriptionFailures(t *testing.T) {
	for name, testCase := range map[string]struct {
		outcome error
		refuse  error
		check   func(error) bool
	}{
		"too long stays the bare sentinel": {
			outcome: wire.ToStatus(ports.ErrAudioTooLong).Err(),
			check: func(err error) bool {
				_, coded := errcode.As(err)
				return errors.Is(err, ports.ErrAudioTooLong) && !coded
			},
		},
		"a model the gateway does not serve is unsupported": {
			refuse: wire.ToStatus(errcode.New(errcode.SettingsProviderUnsupported, "id", ports.KleiaToolkit, "capability", "transcription")).Err(),
			check: func(err error) bool {
				coded, ok := errcode.As(err)
				return ok && coded.Code == errcode.SettingsProviderUnsupported && errors.Is(err, ports.ErrTranscriberUnavailable)
			},
		},
		"a gateway out of reach is unreachable": {
			refuse: status.Error(codes.Unavailable, "down"),
			check: func(err error) bool {
				coded, ok := errcode.As(err)
				return ok && coded.Code == errcode.SettingsProviderUnreachable && coded.Params["id"] == ports.KleiaToolkit &&
					errors.Is(err, ports.ErrTranscriberUnavailable)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			script := &transcribing{scripted: &scripted{}, refuse: testCase.refuse}
			script.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
				if testCase.outcome != nil {
					grpcStatus, _ := status.FromError(testCase.outcome)
					return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Error{Error: grpcStatus.Proto()}})
				}
				return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{}}})
			}
			if _, err := sender(t, script).Send(context.Background(), flacPiece, ports.TranscribeRequest{}, nil); !testCase.check(err) {
				t.Errorf("%v", err)
			}
		})
	}
	// An outcome that is no transcript.
	script := &transcribing{scripted: &scripted{}}
	if _, err := sender(t, script).Send(context.Background(), flacPiece, ports.TranscribeRequest{}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("a document for a transcript: %v", err)
	}
	// A cancel stays a cancel.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sender(t, script).Send(ctx, flacPiece, ports.TranscribeRequest{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
