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

	mu      sync.Mutex
	purpose toolkitpb.UploadPurpose
	sub     *toolkitpb.TranscriptionSubmitRequest
	refuse  error
}

func (s *transcribing) Begin(ctx context.Context, r *toolkitpb.BeginRequest) (*toolkitpb.BeginResponse, error) {
	s.mu.Lock()
	s.purpose = r.GetPurpose()
	s.mu.Unlock()
	return s.scripted.Begin(ctx, r)
}

func (s *transcribing) Submit(_ context.Context, r *toolkitpb.TranscriptionSubmitRequest) (*toolkitpb.TranscriptionSubmitResponse, error) {
	s.called("Submit")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sub = r
	if s.refuse != nil {
		return nil, s.refuse
	}
	return &toolkitpb.TranscriptionSubmitResponse{}, nil
}

func transcriptOutcome(stream toolkitpb.Jobs_WatchServer) error {
	return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Transcript{Transcript: &toolkitpb.Transcript{
		Language: "fr", Duration: durationpb.New(6 * time.Second),
		Segments: []*toolkitpb.Transcript_Segment{{Start: durationpb.New(0), End: durationpb.New(6 * time.Second), Text: "Bonjour"}},
	}}})
}

// sender is the transcription sender of a client reaching s.
func sender(t *testing.T, s *transcribing) remotetranscriber.Sender {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	toolkitpb.RegisterToolkitServer(srv, s)
	toolkitpb.RegisterUploadsServer(srv, s)
	toolkitpb.RegisterTranscriptionServer(srv, s)
	toolkitpb.RegisterJobsServer(srv, s)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	c := toolkitgrpc.New(toolkitgrpc.Options{Jobs: fast, Dialer: func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }})
	t.Cleanup(func() { _ = c.Close() })
	return c.TranscriptionSender(ports.ToolkitSettings{}, "Systran/faster-whisper-small")
}

var flacPiece = []remotetranscriber.Piece{{Data: []byte("fLaC sound"), Format: "flac", Duration: 6 * time.Second}}

func TestARecordingIsTranscribedThroughAJob(t *testing.T) {
	s := &transcribing{scripted: &scripted{}}
	s.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		return transcriptOutcome(stream)
	}
	var progress []int
	tr, err := sender(t, s).Send(context.Background(), flacPiece,
		ports.TranscribeRequest{Language: " FR ", MaxDuration: time.Hour}, func(p int) { progress = append(progress, p) })
	if err != nil || tr.Text() != "Bonjour" || tr.Duration != 6*time.Second || tr.Provider != "" {
		t.Fatalf("%+v, %v", tr, err)
	}
	if s.purpose != toolkitpb.UploadPurpose_UPLOAD_PURPOSE_AUDIO {
		t.Errorf("purpose %s", s.purpose)
	}
	if s.sub.GetLanguage() != "fr" || s.sub.GetModel() != "Systran/faster-whisper-small" || s.sub.GetMaxDuration().AsDuration() != time.Hour {
		t.Errorf("submitted %+v", s.sub)
	}
	if len(progress) != 2 || progress[0] != 0 || progress[1] != 100 {
		t.Errorf("progress %v", progress)
	}
	if s.count("Ack") != 1 {
		t.Errorf("calls %v", s.calls)
	}
}

func TestTheSenderTakesOnePiece(t *testing.T) {
	s := &transcribing{scripted: &scripted{}}
	two := append(append([]remotetranscriber.Piece(nil), flacPiece...), flacPiece...)
	if _, err := sender(t, s).Send(context.Background(), two, ports.TranscribeRequest{}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("two pieces: %v", err)
	}
	if s.count("Begin") != 0 {
		t.Error("two pieces were uploaded")
	}
}

func TestTheTranscriptionCapIsTwiceTheDuration(t *testing.T) {
	s := &transcribing{scripted: &scripted{}}
	s.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
		<-stream.Context().Done()
		return nil
	}
	start := time.Now()
	_, err := sender(t, s).Send(context.Background(), flacPiece, ports.TranscribeRequest{MaxDuration: 50 * time.Millisecond}, nil)
	c, ok := errcode.As(err)
	if !ok || c.Code != errcode.SettingsProviderTimeout || c.Params["capability"] != "transcription" || c.Params["id"] != ports.KleiaToolkit {
		t.Fatalf("past the cap: %v", err)
	}
	if !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("the timeout is not the transcriber's: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("waited %s", d)
	}
	if s.count("Cancel") != 1 {
		t.Errorf("calls %v", s.calls)
	}
}

func TestTranscriptionFailures(t *testing.T) {
	for name, c := range map[string]struct {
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
				c, ok := errcode.As(err)
				return ok && c.Code == errcode.SettingsProviderUnsupported && errors.Is(err, ports.ErrTranscriberUnavailable)
			},
		},
		"a gateway out of reach is unreachable": {
			refuse: status.Error(codes.Unavailable, "down"),
			check: func(err error) bool {
				c, ok := errcode.As(err)
				return ok && c.Code == errcode.SettingsProviderUnreachable && c.Params["id"] == ports.KleiaToolkit &&
					errors.Is(err, ports.ErrTranscriberUnavailable)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := &transcribing{scripted: &scripted{}, refuse: c.refuse}
			s.watch = func(_ *toolkitpb.WatchRequest, stream toolkitpb.Jobs_WatchServer) error {
				if c.outcome != nil {
					st, _ := status.FromError(c.outcome)
					return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Error{Error: st.Proto()}})
				}
				return stream.Send(&toolkitpb.WatchResponse{Cursor: "1", Event: &toolkitpb.WatchResponse_Document{Document: &toolkitpb.ExtractedText{}}})
			}
			if _, err := sender(t, s).Send(context.Background(), flacPiece, ports.TranscribeRequest{}, nil); !c.check(err) {
				t.Errorf("%v", err)
			}
		})
	}
	// An outcome that is no transcript.
	s := &transcribing{scripted: &scripted{}}
	if _, err := sender(t, s).Send(context.Background(), flacPiece, ports.TranscribeRequest{}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("a document for a transcript: %v", err)
	}
	// A cancel stays a cancel.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := sender(t, s).Send(ctx, flacPiece, ports.TranscribeRequest{}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
