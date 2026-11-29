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
	reqs   chan ports.TranscribeRequest
	answer func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error)
}

func newTranscriber(answer func(ctx context.Context, req ports.TranscribeRequest) (ports.Transcript, error)) *transcriber {
	return &transcriber{reqs: make(chan ports.TranscribeRequest, 16), answer: answer}
}

func (f *transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest, _ func(int)) (ports.Transcript, error) {
	f.reqs <- req
	return f.answer(ctx, req)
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

// newAudioRig is a rig whose gateway transcribes with t, documents with
// docs (nil: none).
func newAudioRig(t *testing.T, l gateway.Limits, tr ports.Transcriber, docs ports.TextExtractor) *rig {
	t.Helper()
	r := newRig(t, l, docs, nil)
	r.deps.Upstreams.Transcriber = tr
	r.deps.Errors = audioNames{}
	r.g = gateway.New(r.deps)
	return r
}

// uploadFor uploads data whole for purpose and returns its id.
func (r *rig) uploadFor(t *testing.T, purpose gateway.UploadPurpose, data []byte) string {
	t.Helper()
	sum := sha256.Sum256(data)
	id, err := r.g.BeginUploadFor(owner, purpose, int64(len(data)), sum[:])
	if err != nil {
		t.Fatal(err)
	}
	if u, err := r.g.AppendUpload(owner, id, 0, data); err != nil || u.State != gateway.UploadVerified {
		t.Fatalf("append: %+v, %v", u, err)
	}
	return id
}

func TestARecordingRunsThroughItsJob(t *testing.T) {
	tr := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{Language: "fr", Duration: 6 * time.Second, Provider: "kleia_toolkit",
			Segments: []ports.TranscriptSegment{{Start: 0, End: 6 * time.Second, Text: "Bonjour"}}}, nil
	})
	r := newAudioRig(t, gateway.Limits{}, tr, nil)
	if caps := r.g.Info().Capabilities; !slices.Contains(caps, ports.CapabilityTranscription) {
		t.Errorf("capabilities %v lack transcription", caps)
	}
	r.start(t)
	id := r.uploadFor(t, gateway.PurposeAudio, []byte("fLaC sound"))
	if _, err := r.g.SubmitTranscription(owner, jobA, id, "fr", "", time.Hour); err != nil {
		t.Fatal(err)
	}
	u := r.outcome(t, jobA)
	if u.Transcript == nil || u.Result != nil || u.Err != nil {
		t.Fatalf("outcome %+v", u)
	}
	if u.Transcript.Text() != "Bonjour" || u.Transcript.Provider != "" || u.Transcript.Language != "fr" {
		t.Errorf("transcript %+v", *u.Transcript)
	}
	req := <-tr.reqs
	if string(req.Data) != "fLaC sound" || req.Language != "fr" || req.MaxDuration != time.Hour {
		t.Errorf("upstream request %q %q %s", req.Data, req.Language, req.MaxDuration)
	}
	if r.files.count() != 0 || r.uploads.count() != 0 {
		t.Error("the upload outlived its job")
	}
}

func TestAudioUploadRules(t *testing.T) {
	never := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, errors.New("never called")
	})
	r := newAudioRig(t, gateway.Limits{AudioBytes: 10}, never, answering("text"))
	sum := sha256.Sum256(nil)
	_, err := r.g.BeginUploadFor(owner, gateway.PurposeAudio, 11, sum[:])
	if c, ok := errcode.As(err); !ok || c.Code != errcode.TranscriptionFileTooLarge || c.Params["limit"] != "1" || c.Params["source"] != "provider" {
		t.Errorf("over the audio limit: %v", err)
	}
	if _, err := r.g.BeginUploadFor(owner, "", 5, sum[:]); !errors.Is(err, gateway.ErrInvalidUpload) {
		t.Errorf("no purpose: %v", err)
	}
	// A document of 11 bytes stays under its own limit.
	if _, err := r.g.BeginUploadFor(owner, gateway.PurposeDocument, 11, sum[:]); err != nil {
		t.Errorf("a document: %v", err)
	}
	// Without a transcription upstream, an audio upload is not served.
	docs := newRig(t, gateway.Limits{}, answering("text"), nil)
	if _, err := docs.g.BeginUploadFor(owner, gateway.PurposeAudio, 5, sum[:]); !errors.Is(err, gateway.ErrNotConfigured) ||
		!isCode(err, errcode.SettingsProviderUnsupported) {
		t.Errorf("audio without speaches: %v", err)
	}
	if _, err := docs.g.SubmitTranscription(owner, jobA, "u", "", "", 0); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("submit without speaches: %v", err)
	}
	// Without a document upstream, a document upload is not served.
	audio := newAudioRig(t, gateway.Limits{}, never, nil)
	if _, err := audio.g.BeginUploadFor(owner, gateway.PurposeDocument, 5, sum[:]); !errors.Is(err, gateway.ErrNotConfigured) {
		t.Errorf("a document without docling: %v", err)
	}
}

func TestTranscriptionSubmitRules(t *testing.T) {
	never := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, errors.New("never called")
	})
	r := newAudioRig(t, gateway.Limits{}, never, answering("text"))
	doc := r.upload(t, []byte("a document"))
	audio := r.uploadFor(t, gateway.PurposeAudio, []byte("a recording"))
	_, err := r.g.SubmitTranscription(owner, jobA, audio, "", "whisper-large", 0)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["capability"] != "transcription" {
		t.Errorf("another model: %v", err)
	}
	if _, err := r.g.SubmitTranscription(owner, jobA, doc, "", "", 0); !errors.Is(err, gateway.ErrUploadPurpose) {
		t.Errorf("a document's upload: %v", err)
	}
	if _, err := r.g.SubmitDocument(owner, jobB, audio, "application/pdf"); !errors.Is(err, gateway.ErrUploadPurpose) {
		t.Errorf("a recording's upload as a document: %v", err)
	}
	if _, err := r.g.SubmitTranscription(owner, "not-a-uuid", audio, "", "", 0); !errors.Is(err, gateway.ErrInvalidJobID) {
		t.Errorf("a bad job id: %v", err)
	}
	if _, err := r.g.SubmitTranscription(context.Background(), jobA, audio, "", "", 0); !errors.Is(err, gateway.ErrUnauthenticated) {
		t.Errorf("no identity: %v", err)
	}
	job, err := r.g.SubmitTranscription(owner, jobA, audio, "", gateway.DefaultTranscriptionModel, 0)
	if err != nil || job.State != gateway.JobQueued {
		t.Fatalf("the served model, the default one: %+v, %v", job, err)
	}
	if again, err := r.g.SubmitTranscription(owner, jobA, audio, "", "", 0); err != nil || again.ID != job.ID {
		t.Errorf("submitted again: %+v, %v", again, err)
	}
	if _, err := r.g.SubmitTranscription(owner, jobA, doc, "", "", 0); !errors.Is(err, gateway.ErrJobExists) {
		t.Errorf("the same id over another upload: %v", err)
	}
}

func TestATranscriptionFailureKeepsItsSentinelAndTimeoutItsCapability(t *testing.T) {
	tooLong := newTranscriber(func(context.Context, ports.TranscribeRequest) (ports.Transcript, error) {
		return ports.Transcript{}, ports.ErrAudioTooLong
	})
	r := newAudioRig(t, gateway.Limits{}, tooLong, nil)
	r.start(t)
	if _, err := r.g.SubmitTranscription(owner, jobA, r.uploadFor(t, gateway.PurposeAudio, []byte("long")), "", "", time.Minute); err != nil {
		t.Fatal(err)
	}
	u := r.outcome(t, jobA)
	if _, coded := errcode.As(u.Err); !errors.Is(u.Err, ports.ErrAudioTooLong) || coded {
		t.Errorf("too long: %v, want the bare sentinel", u.Err)
	}

	slow := newTranscriber(func(ctx context.Context, _ ports.TranscribeRequest) (ports.Transcript, error) {
		<-ctx.Done()
		return ports.Transcript{}, ctx.Err()
	})
	s := newAudioRig(t, gateway.Limits{Transcriptions: gateway.Queue{Timeout: 10 * time.Millisecond}}, slow, nil)
	s.start(t)
	if _, err := s.g.SubmitTranscription(owner, jobB, s.uploadFor(t, gateway.PurposeAudio, []byte("slow")), "", "", 0); err != nil {
		t.Fatal(err)
	}
	u = s.outcome(t, jobB)
	if c, ok := errcode.As(u.Err); !ok || c.Code != errcode.SettingsProviderTimeout || c.Params["capability"] != "transcription" ||
		c.Params["id"] != ports.KleiaToolkit {
		t.Errorf("past its timeout: %v", u.Err)
	}
}

func TestDefaultTranscriptionLimits(t *testing.T) {
	l := gateway.DefaultLimits()
	if l.AudioBytes != 256<<20 || l.Transcriptions != (gateway.Queue{Workers: 1, Size: 16, Timeout: 115 * time.Minute}) {
		t.Errorf("defaults %+v", l)
	}
}

func TestLoadConfigReadsSpeaches(t *testing.T) {
	c, err := gateway.LoadConfig(env(map[string]string{
		"KLEIA_TOOLKIT_SPEACHES_URL":        " http://speaches:8000/ ",
		"KLEIA_TOOLKIT_TRANSCRIPTION_MODEL": "large-v3",
		"KLEIA_TOOLKIT_AUDIO_MAX_BYTES":     "1048576",
		"KLEIA_TOOLKIT_SPEACHES_WORKERS":    "2",
		"KLEIA_TOOLKIT_SPEACHES_TIMEOUT":    "90m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.SpeachesURL != "http://speaches:8000" || c.TranscriptionModel != "large-v3" || c.Limits.AudioBytes != 1<<20 ||
		c.Limits.Transcriptions != (gateway.Queue{Workers: 2, Timeout: 90 * time.Minute}) {
		t.Errorf("config %+v", c)
	}
	for name, e := range map[string]map[string]string{
		"a non-http speaches": {"KLEIA_TOOLKIT_SPEACHES_URL": "ftp://speaches"},
		"no audio limit":      {"KLEIA_TOOLKIT_AUDIO_MAX_BYTES": "0"},
		"a bad timeout":       {"KLEIA_TOOLKIT_SPEACHES_TIMEOUT": "soon"},
	} {
		if _, err := gateway.LoadConfig(env(e)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
