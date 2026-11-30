package gateway_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// transcriber is a fake speaches upstream: it records each request and
// answers with answer.
type transcriber struct {
	requests chan ports.TranscribeRequest
	answer   func(ctx context.Context, request ports.TranscribeRequest) (ports.Transcript, error)
}

func newTranscriber(answer func(ctx context.Context, request ports.TranscribeRequest) (ports.Transcript, error)) *transcriber {
	return &transcriber{requests: make(chan ports.TranscribeRequest, 16), answer: answer}
}

func (fake *transcriber) Transcribe(ctx context.Context, request ports.TranscribeRequest, _ func(int)) (ports.Transcript, error) {
	fake.requests <- request
	return fake.answer(ctx, request)
}

// audioNames is the registry of the transcription's sentinels.
type audioNames struct{}

func (audioNames) Name(err error) string {
	if errors.Is(err, ports.ErrAudioTooLong) {
		return "transcription.audio_too_long"
	}
	return ""
}

func (audioNames) Sentinel(name string) (error, bool) {
	if name == "transcription.audio_too_long" {
		return ports.ErrAudioTooLong, true
	}
	return nil, false
}

// newAudioRig is a rig whose gateway transcribes with transcriber, documents with
// documents (nil: none).
func newAudioRig(t *testing.T, limits gateway.Limits, transcriber ports.Transcriber, documents ports.TextExtractor) *rig {
	t.Helper()
	rig := newRig(t, limits, documents, nil)
	rig.dependencies.Upstreams.Transcriber = transcriber
	rig.dependencies.Errors = audioNames{}
	rig.gateway = gateway.New(rig.dependencies)
	return rig
}

// uploadFor uploads data whole for purpose and returns its id.
func (rig *rig) uploadFor(t *testing.T, purpose gateway.UploadPurpose, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	id, err := rig.gateway.BeginUploadFor(owner, purpose, int64(len(data)), sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if upload, err := rig.gateway.AppendUpload(owner, id, 0, data); err != nil || upload.State != gateway.UploadVerified {
		t.Fatalf("append: %+v, %v", upload, err)
	}
	return id
}

func TestARecordingRunsThroughItsJob(t *testing.T) {
	transcriber := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Language: "fr", Duration: 6 * time.Second, Provider: "kleia_toolkit",
			Segments: []ports.TranscriptSegment{{Start: 0, End: 6 * time.Second, Text: "Bonjour"}}}, nil
	})
	rig := newAudioRig(t, gateway.Limits{}, transcriber, nil)
	if capabilities := rig.gateway.Info().Capabilities; !slices.Contains(capabilities, ports.CapabilityTranscription) {
		t.Errorf("capabilities %v lack transcription", capabilities)
	}
	rig.start(t)
	id := rig.uploadFor(t, gateway.PurposeAudio, []byte("fLaC sound"))
	if _, err := rig.gateway.SubmitTranscription(owner, jobA, id, "fr", "", time.Hour); err != nil {
		t.Fatal(err)
	}
	update := rig.outcome(t, jobA)
	if update.Transcript == nil || update.Result != nil || update.Error != nil {
		t.Fatalf("outcome %+v", update)
	}
	if update.Transcript.Text() != "Bonjour" || update.Transcript.Provider != "" || update.Transcript.Language != "fr" {
		t.Errorf("transcript %+v", *update.Transcript)
	}
	request := <-transcriber.requests
	if string(request.Data) != "fLaC sound" || request.Language != "fr" || request.MaxDuration != time.Hour {
		t.Errorf("upstream request %q %q %s", request.Data, request.Language, request.MaxDuration)
	}
	if rig.files.count() != 0 || rig.uploads.count() != 0 {
		t.Error("the upload outlived its job")
	}
}

func TestAudioUploadRules(t *testing.T) {
	never := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, errors.New("never called")
	})
	rig := newAudioRig(t, gateway.Limits{AudioBytes: 10}, never, answering("text"))
	sum := sha256.Sum256(nil)
	_, err := rig.gateway.BeginUploadFor(owner, gateway.PurposeAudio, 11, sum[:])
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.TranscriptionFileTooLarge || coded.Params["limit"] != "1" || coded.Params["source"] != "provider" {
		t.Errorf("over the audio limit: %v", err)
	}
	if _, err := rig.gateway.BeginUploadFor(owner, "", 5, sum[:]); !errors.Is(err, gateway.ErrInvalidUpload) {
		t.Errorf("no purpose: %v", err)
	}
	// A document of 11 bytes stays under its own limit.
	if _, err := rig.gateway.BeginUploadFor(owner, gateway.PurposeDocument, 11, sum[:]); err != nil {
		t.Errorf("a document: %v", err)
	}
	// Without a transcription upstream, an audio upload is not served.
	documents := newRig(t, gateway.Limits{}, answering("text"), nil)
	if _, err := documents.gateway.BeginUploadFor(owner, gateway.PurposeAudio, 5, sum[:]); !errors.Is(err, gateway.ErrNotConfigured) ||
		!isCode(err, errcode.SettingsProviderUnsupported) {
		t.Errorf("audio without speaches: %v", err)
	}
	if _, err := documents.gateway.SubmitTranscription(owner, jobA, "u", "", "", 0); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("submit without speaches: %v", err)
	}
	// Without a document upstream, a document upload is not served.
	audio := newAudioRig(t, gateway.Limits{}, never, nil)
	if _, err := audio.gateway.BeginUploadFor(owner, gateway.PurposeDocument, 5, sum[:]); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("a document without docling: %v", err)
	}
}

func TestTranscriptionSubmitRules(t *testing.T) {
	never := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, errors.New("never called")
	})
	rig := newAudioRig(t, gateway.Limits{}, never, answering("text"))
	document := rig.upload(t, []byte("a document"))
	audio := rig.uploadFor(t, gateway.PurposeAudio, []byte("a recording"))
	_, err := rig.gateway.SubmitTranscription(owner, jobA, audio, "", "whisper-large", 0)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "transcription" {
		t.Errorf("another model: %v", err)
	}
	if _, err := rig.gateway.SubmitTranscription(owner, jobA, document, "", "", 0); !errors.Is(err, gateway.ErrUploadPurpose) {
		t.Errorf("a document's upload: %v", err)
	}
	if _, err := rig.gateway.SubmitDocument(owner, jobB, audio, "application/pdf"); !errors.Is(err, gateway.ErrUploadPurpose) {
		t.Errorf("a recording's upload as a document: %v", err)
	}
	if _, err := rig.gateway.SubmitTranscription(owner, "not-a-uuid", audio, "", "", 0); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("a bad job id: %v", err)
	}
	if _, err := rig.gateway.SubmitTranscription(context.Background(), jobA, audio, "", "", 0); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	job, err := rig.gateway.SubmitTranscription(owner, jobA, audio, "", gateway.DefaultTranscriptionModel, 0)
	if err != nil || job.State != gateway.JobQueued {
		t.Fatalf("the served model, the default one: %+v, %v", job, err)
	}
	if again, err := rig.gateway.SubmitTranscription(owner, jobA, audio, "", "", 0); err != nil || again.ID != job.ID {
		t.Errorf("submitted again: %+v, %v", again, err)
	}
	if _, err := rig.gateway.SubmitTranscription(owner, jobA, document, "", "", 0); !errors.Is(err, gateway.ErrJobExists) {
		t.Errorf("the same id over another upload: %v", err)
	}
}

func TestATranscriptionFailureKeepsItsSentinelAndTimeoutItsCapability(t *testing.T) {
	tooLong := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, ports.ErrAudioTooLong
	})
	tooLongRig := newAudioRig(t, gateway.Limits{}, tooLong, nil)
	tooLongRig.start(t)
	if _, err := tooLongRig.gateway.SubmitTranscription(owner, jobA, tooLongRig.uploadFor(t, gateway.PurposeAudio, []byte("long")), "", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	update := tooLongRig.outcome(t, jobA)
	if _, coded := errcode.As(update.Error); !errors.Is(update.Error, ports.ErrAudioTooLong) || coded {
		t.Errorf("too long: %v, want the bare sentinel", update.Error)
	}

	slow := newTranscriber(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		<-ctx.Done()
		return ports.Transcript{}, ctx.Err()
	})
	slowRig := newAudioRig(t, gateway.Limits{Transcriptions: gateway.Queue{Timeout: 10 * time.Millisecond}}, slow, nil)
	slowRig.start(t)
	if _, err := slowRig.gateway.SubmitTranscription(owner, jobB, slowRig.uploadFor(t, gateway.PurposeAudio, []byte("slow")), "", "", 0); err != nil {
		t.Fatal(err)
	}
	update = slowRig.outcome(t, jobB)
	if coded, ok := errcode.As(update.Error); !ok || coded.Code != errcode.SettingsProviderTimeout || coded.Params["capability"] != "transcription" ||
		coded.Params["id"] != ports.KleiaToolkit {
		t.Errorf("past its timeout: %v", update.Error)
	}
}

func TestDefaultTranscriptionLimits(t *testing.T) {
	limits := gateway.DefaultLimits()
	if limits.AudioBytes != 256<<20 || limits.Transcriptions != (gateway.Queue{Workers: 1, Size: 16, Timeout: 115 * time.Minute}) {
		t.Errorf("defaults %+v", limits)
	}
}

func TestLoadConfigReadsSpeaches(t *testing.T) {
	config, err := gateway.LoadConfig(environment(map[string]string{
		"KLEIA_TOOLKIT_SPEACHES_URL":        " http://speaches:8000/ ",
		"KLEIA_TOOLKIT_TRANSCRIPTION_MODEL": "large-v3",
		"KLEIA_TOOLKIT_AUDIO_MAX_BYTES":     "1048576",
		"KLEIA_TOOLKIT_SPEACHES_WORKERS":    "2",
		"KLEIA_TOOLKIT_SPEACHES_TIMEOUT":    "90m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if config.SpeachesURL != "http://speaches:8000" || config.TranscriptionModel != "large-v3" || config.Limits.AudioBytes != 1<<20 ||
		config.Limits.Transcriptions != (gateway.Queue{Workers: 2, Timeout: 90 * time.Minute}) {
		t.Errorf("config %+v", config)
	}
	for name, variables := range map[string]map[string]string{
		"a non-http speaches": {"KLEIA_TOOLKIT_SPEACHES_URL": "ftp://speaches"},
		"no audio limit":      {"KLEIA_TOOLKIT_AUDIO_MAX_BYTES": "0"},
		"a bad timeout":       {"KLEIA_TOOLKIT_SPEACHES_TIMEOUT": "soon"},
	} {
		if _, err := gateway.LoadConfig(environment(variables)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
