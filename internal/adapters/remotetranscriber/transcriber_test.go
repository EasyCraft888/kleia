package remotetranscriber_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The acceptance scenarios (features/attachments/remote-transcription.feature)
// cover the flows; these are the edges they do not reach.

const secret = "sk-secret-unit"

var mp3 = append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00spoken words"), make([]byte, 1024)...)

type keychain map[ports.SecretRef]string

func (k keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := k[ref]; ok {
		return v, nil
	}
	return "", ports.ErrSecretNotFound
}

// ffmpeg is a system ffmpeg writing seconds of silence, or failing.
type ffmpeg struct {
	seconds int
	exit    int
	err     error
	mu      sync.Mutex
	args    [][]string
}

func (f *ffmpeg) Locate(string) (string, error) { return "/usr/bin/ffmpeg", nil }

func (f *ffmpeg) Run(_ context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	f.mu.Lock()
	f.args = append(f.args, req.Args)
	f.mu.Unlock()
	if f.err != nil || f.exit != 0 {
		return ports.ProcessResult{ExitCode: f.exit}, f.err
	}
	out := req.Args[len(req.Args)-1]
	if req.Args[len(req.Args)-2] == "flac" {
		return ports.ProcessResult{}, os.WriteFile(out, flacFile(f.seconds), 0o600)
	}
	data := f.seconds * 32000
	b := make([]byte, 44+data)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], 32000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data)) //nolint:gosec // a test recording
	return ports.ProcessResult{}, os.WriteFile(out, b, 0o600)
}

// flacFile is a 16 kHz mono FLAC file of seconds, as far as its STREAMINFO
// tells: no frames follow it.
func flacFile(seconds int) []byte {
	b := make([]byte, 8+34)
	copy(b, "fLaC")
	b[4], b[7] = 0x80, 34
	binary.BigEndian.PutUint64(b[18:], 16000<<44|15<<36|uint64(seconds)*16000) //nolint:gosec // a test length
	return b
}

// server answers each request with the next answer, and keeps the uploads.
type server struct {
	mu      sync.Mutex
	answers []func(w http.ResponseWriter)
	auth    []string
	files   [][]byte
	formats []string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, _, _ := r.FormFile("file")
	var data []byte
	if file != nil {
		data, _ = io.ReadAll(file)
	}
	s.auth = append(s.auth, r.Header.Get("Authorization"))
	s.files = append(s.files, data)
	s.formats = append(s.formats, r.FormValue("response_format"))
	n := len(s.auth) - 1
	if n >= len(s.answers) {
		w.WriteHeader(http.StatusTeapot)
		return
	}
	s.answers[n](w)
}

func status(code int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}
}

func newTranscriber(t *testing.T, s *server, f *ffmpeg, o remotetranscriber.Options) *remotetranscriber.Transcriber {
	t.Helper()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	o.Provider = ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: srv.URL + "/v1/", APIKey: o.Provider.APIKey}
	if o.Secrets == nil {
		o.Secrets = keychain{"provider/openai": secret}
	}
	o.Model = "whisper-1"
	if f != nil {
		o.Locator, o.Runner = f, f
	}
	tr, err := remotetranscriber.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// captureLog sends the default logger to a buffer for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestAFailedCallIsLoggedOnceWithoutContentNorKey(t *testing.T) {
	log := captureLog(t)
	s := &server{answers: []func(http.ResponseWriter){
		status(401, `{"error": {"message": "Incorrect API key provided: `+secret+`", "code": "invalid_api_key"}}`),
	}}
	tr := newTranscriber(t, s, nil, remotetranscriber.Options{Provider: ports.ProviderConfig{APIKey: "provider/openai"}})
	_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnauthorized {
		t.Fatalf("err %v", err)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("%d lines: %s", len(lines), log)
	}
	line := lines[0]
	for _, want := range []string{"level=WARN", `msg="transcription: remote provider failed"`, "capability=transcription", "provider=openai", "status=401"} {
		if !strings.Contains(line, want) {
			t.Errorf("no %s in %s", want, line)
		}
	}
	for _, never := range []string{secret, "spoken words", "Incorrect"} {
		if strings.Contains(line, never) {
			t.Errorf("%q in the log: %s", never, line)
		}
	}
}

func TestACancelIsNotLogged(t *testing.T) {
	log := captureLog(t)
	ctx, cancel := context.WithCancel(context.Background())
	s := &server{answers: []func(http.ResponseWriter){func(w http.ResponseWriter) {
		cancel()
		time.Sleep(50 * time.Millisecond)
		status(200, `{"text": "late"}`)(w)
	}}}
	tr := newTranscriber(t, s, nil, remotetranscriber.Options{})
	_, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: mp3}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if _, ok := errcode.As(err); ok {
		t.Errorf("a cancel with a code: %v", err)
	}
	if log.Len() != 0 {
		t.Errorf("logged: %s", log)
	}
}

func TestAFFmpegThatFailsOnTheFileIsUnreadable(t *testing.T) {
	s := &server{}
	mov := append([]byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"), make([]byte, 64)...)
	tr := newTranscriber(t, s, &ffmpeg{exit: 1}, remotetranscriber.Options{})
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("exit 1: %v", err)
	}
	tr = newTranscriber(t, s, &ffmpeg{err: ports.ErrProcessStart}, remotetranscriber.Options{})
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("no start: %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: []byte("plain text, no sound")}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("not audio: %v", err)
	}
	if len(s.auth) != 0 {
		t.Errorf("%d requests", len(s.auth))
	}
}

// With a duration limit, the system ffmpeg measures a recording the
// provider takes as it is; it is still sent as it is.
func TestALimitedRecordingIsMeasuredThenSentAsItIs(t *testing.T) {
	s := &server{answers: []func(http.ResponseWriter){status(200, `{"text": "Hello"}`)}}
	f := &ffmpeg{seconds: 7}
	tr := newTranscriber(t, s, f, remotetranscriber.Options{})
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3, MaxDuration: time.Minute, Language: " FR "}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.args) != 1 || !bytes.Equal(s.files[0], mp3) || s.auth[0] != "" {
		t.Errorf("runs %d, upload as is %v, auth %q", len(f.args), bytes.Equal(s.files[0], mp3), s.auth[0])
	}
	if got.Duration != 7*time.Second || got.Decoder != "" || got.Language != "fr" ||
		len(got.Segments) != 1 || got.Segments[0].End != 7*time.Second {
		t.Errorf("%+v", got)
	}
}

// Plain text without a local decoder: one segment, and no time invented.
func TestPlainTextWithoutADecoderHasNoInventedTime(t *testing.T) {
	s := &server{answers: []func(http.ResponseWriter){
		status(400, `{"error": {"param": "response_format", "code": "unsupported_value"}}`),
		status(200, `{"text": "Hello"}`),
	}}
	tr := newTranscriber(t, s, nil, remotetranscriber.Options{})
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(s.formats) != "[verbose_json json]" || got.Duration != 0 || len(got.Segments) != 1 ||
		got.Segments[0].Start != 0 || got.Segments[0].End != 0 || got.Language != "" {
		t.Errorf("%v %+v", s.formats, got)
	}
}

// The plain-text switch is made once, on the first request only.
func TestAFormatRefusedOnALaterChunkIsUnavailable(t *testing.T) {
	log := captureLog(t)
	s := &server{answers: []func(http.ResponseWriter){
		status(200, `{"text": "one", "language": "english", "duration": 1, "segments": [{"start": 0, "end": 1, "text": "one"}]}`),
		status(400, `{"error": {"param": "response_format"}}`),
	}}
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 64)...)
	tr := newTranscriber(t, s, &ffmpeg{seconds: 3}, remotetranscriber.Options{MaxUploadBytes: 64<<10 + 32000})
	_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: append(wav, make([]byte, 128<<10)...)}, nil)
	if !errors.Is(err, ports.ErrTranscriberUnavailable) || len(s.auth) != 2 {
		t.Errorf("%v after %d requests", err, len(s.auth))
	}
	if strings.Count(log.String(), "remote provider failed") != 1 {
		t.Errorf("log: %s", log)
	}
}

func TestNewRefusesWhatCannotTranscribe(t *testing.T) {
	for name, o := range map[string]remotetranscriber.Options{
		"kind":    {Provider: ports.ProviderConfig{ID: "a", Kind: "anthropic", BaseURL: "https://x"}},
		"address": {Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: " "}},
	} {
		tr, err := remotetranscriber.New(o)
		c, ok := errcode.As(err)
		if tr != nil || !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["capability"] != "transcription" ||
			!errors.Is(err, ports.ErrTranscriberUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	tr, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: "https://x"}, MaxUploadBytes: 1000,
	})
	if tr != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("tiny limit: %v", err)
	}
}

func TestAKeyWithoutAKeychainIsMissing(t *testing.T) {
	tr, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: "https://x.invalid", APIKey: "provider/a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderKeyMissing {
		t.Errorf("%v", err)
	}
}

// A decoder that writes no sound means the file has none.
func TestAnEmptyDecodeIsUnreadable(t *testing.T) {
	s := &server{}
	mov := append([]byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"), make([]byte, 64)...)
	tr := newTranscriber(t, s, &ffmpeg{seconds: 0}, remotetranscriber.Options{})
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("no sound: %v", err)
	}
	if len(s.auth) != 0 {
		t.Errorf("%d requests", len(s.auth))
	}
}

// A recording dropped once it was sent, as the provider found it too long,
// is logged once.
func TestARecordingDroppedAfterItsUploadIsLogged(t *testing.T) {
	log := captureLog(t)
	s := &server{answers: []func(http.ResponseWriter){
		status(200, `{"text": "words", "language": "english", "duration": 120, "segments": [{"start": 0, "end": 2, "text": "words"}]}`),
	}}
	tr := newTranscriber(t, s, nil, remotetranscriber.Options{})
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3, MaxDuration: time.Minute}, nil)
	if !errors.Is(err, ports.ErrAudioTooLong) || got.Text() != "" {
		t.Fatalf("%q %v", got.Text(), err)
	}
	line := strings.TrimSpace(log.String())
	if strings.Count(line, "\n") != 0 || !strings.Contains(line, "provider=openai") || !strings.Contains(line, "capability=transcription") ||
		strings.Contains(line, "words") {
		t.Errorf("log: %s", line)
	}
}
