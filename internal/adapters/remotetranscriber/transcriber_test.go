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

func (fake keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if value, ok := fake[ref]; ok {
		return value, nil
	}
	return "", ports.ErrSecretNotFound
}

// ffmpeg is a system ffmpeg writing seconds of silence, or failing.
type ffmpeg struct {
	seconds   int
	exit      int
	err       error
	mu        sync.Mutex
	arguments [][]string
}

func (fake *ffmpeg) Locate(string) (string, error) { return "/usr/bin/ffmpeg", nil }

func (fake *ffmpeg) Run(_ context.Context, request ports.ProcessRequest) (ports.ProcessResult, error) {
	fake.mu.Lock()
	fake.arguments = append(fake.arguments, request.Args)
	fake.mu.Unlock()
	if fake.err != nil || fake.exit != 0 {
		return ports.ProcessResult{ExitCode: fake.exit}, fake.err
	}
	out := request.Args[len(request.Args)-1]
	if request.Args[len(request.Args)-2] == "flac" {
		return ports.ProcessResult{}, os.WriteFile(out, flacFile(fake.seconds), 0o600)
	}
	data := fake.seconds * 32000
	wav := make([]byte, 44+data)
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 16000)
	binary.LittleEndian.PutUint32(wav[28:], 32000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(data)) //nolint:gosec // a test recording
	return ports.ProcessResult{}, os.WriteFile(out, wav, 0o600)
}

// flacFile is a 16 kHz mono FLAC file of seconds, as far as its STREAMINFO
// tells: no frames follow it.
func flacFile(seconds int) []byte {
	flac := make([]byte, 8+34)
	copy(flac, "fLaC")
	flac[4], flac[7] = 0x80, 34
	binary.BigEndian.PutUint64(flac[18:], 16000<<44|15<<36|uint64(seconds)*16000) //nolint:gosec // a test length
	return flac
}

// server answers each request with the next answer, and keeps the uploads.
type server struct {
	mu             sync.Mutex
	answers        []func(writer http.ResponseWriter)
	authorizations []string
	files          [][]byte
	formats        []string
}

func (api *server) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	api.mu.Lock()
	defer api.mu.Unlock()
	file, _, _ := request.FormFile("file")
	var data []byte
	if file != nil {
		data, _ = io.ReadAll(file)
	}
	api.authorizations = append(api.authorizations, request.Header.Get("Authorization"))
	api.files = append(api.files, data)
	api.formats = append(api.formats, request.FormValue("response_format"))
	count := len(api.authorizations) - 1
	if count >= len(api.answers) {
		writer.WriteHeader(http.StatusTeapot)
		return
	}
	api.answers[count](writer)
}

func status(code int, body string) func(http.ResponseWriter) {
	return func(writer http.ResponseWriter) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(code)
		_, _ = io.WriteString(writer, body)
	}
}

func newTranscriber(t *testing.T, api *server, decoder *ffmpeg, options remotetranscriber.Options) *remotetranscriber.Transcriber {
	t.Helper()
	httpServer := httptest.NewServer(api)
	t.Cleanup(httpServer.Close)
	options.Provider = ports.ProviderConfig{ID: "openai", Kind: "openai", BaseURL: httpServer.URL + "/v1/", APIKey: options.Provider.APIKey}
	if options.Secrets == nil {
		options.Secrets = keychain{"provider/openai": secret}
	}
	options.Model = "whisper-1"
	if decoder != nil {
		options.Locator, options.Runner = decoder, decoder
	}
	transcriber, err := remotetranscriber.New(options)
	if err != nil {
		t.Fatal(err)
	}
	return transcriber
}

// captureLog sends the default logger to a buffer for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestAFailedCallIsLoggedOnceWithoutContentNorKey(t *testing.T) {
	log := captureLog(t)
	api := &server{answers: []func(http.ResponseWriter){
		status(401, `{"error": {"message": "Incorrect API key provided: `+secret+`", "code": "invalid_api_key"}}`),
	}}
	transcriber := newTranscriber(t, api, nil, remotetranscriber.Options{Provider: ports.ProviderConfig{APIKey: "provider/openai"}})
	_, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderUnauthorized {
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
	api := &server{answers: []func(http.ResponseWriter){func(writer http.ResponseWriter) {
		cancel()
		time.Sleep(50 * time.Millisecond)
		status(200, `{"text": "late"}`)(writer)
	}}}
	transcriber := newTranscriber(t, api, nil, remotetranscriber.Options{})
	_, err := transcriber.Transcribe(ctx, ports.TranscribeRequest{Data: mp3}, nil)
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
	api := &server{}
	mov := append([]byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"), make([]byte, 64)...)
	transcriber := newTranscriber(t, api, &ffmpeg{exit: 1}, remotetranscriber.Options{})
	if _, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("exit 1: %v", err)
	}
	transcriber = newTranscriber(t, api, &ffmpeg{err: ports.ErrProcessStart}, remotetranscriber.Options{})
	if _, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("no start: %v", err)
	}
	if _, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: []byte("plain text, no sound")}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("not audio: %v", err)
	}
	if len(api.authorizations) != 0 {
		t.Errorf("%d requests", len(api.authorizations))
	}
}

// With a duration limit, the system ffmpeg measures a recording the
// provider takes as it is; it is still sent as it is.
func TestALimitedRecordingIsMeasuredThenSentAsItIs(t *testing.T) {
	api := &server{answers: []func(http.ResponseWriter){status(200, `{"text": "Hello"}`)}}
	decoder := &ffmpeg{seconds: 7}
	transcriber := newTranscriber(t, api, decoder, remotetranscriber.Options{})
	got, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3, MaxDuration: time.Minute, Language: " FR "}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoder.arguments) != 1 || !bytes.Equal(api.files[0], mp3) || api.authorizations[0] != "" {
		t.Errorf("runs %d, upload as is %v, auth %q", len(decoder.arguments), bytes.Equal(api.files[0], mp3), api.authorizations[0])
	}
	if got.Duration != 7*time.Second || got.Decoder != "" || got.Language != "fr" ||
		len(got.Segments) != 1 || got.Segments[0].End != 7*time.Second {
		t.Errorf("%+v", got)
	}
}

// Plain text without a local decoder: one segment, and no time invented.
func TestPlainTextWithoutADecoderHasNoInventedTime(t *testing.T) {
	api := &server{answers: []func(http.ResponseWriter){
		status(400, `{"error": {"param": "response_format", "code": "unsupported_value"}}`),
		status(200, `{"text": "Hello"}`),
	}}
	transcriber := newTranscriber(t, api, nil, remotetranscriber.Options{})
	got, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(api.formats) != "[verbose_json json]" || got.Duration != 0 || len(got.Segments) != 1 ||
		got.Segments[0].Start != 0 || got.Segments[0].End != 0 || got.Language != "" {
		t.Errorf("%v %+v", api.formats, got)
	}
}

// The plain-text switch is made once, on the first request only.
func TestAFormatRefusedOnALaterChunkIsUnavailable(t *testing.T) {
	log := captureLog(t)
	api := &server{answers: []func(http.ResponseWriter){
		status(200, `{"text": "one", "language": "english", "duration": 1, "segments": [{"start": 0, "end": 1, "text": "one"}]}`),
		status(400, `{"error": {"param": "response_format"}}`),
	}}
	wav := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt "), make([]byte, 64)...)
	transcriber := newTranscriber(t, api, &ffmpeg{seconds: 3}, remotetranscriber.Options{MaxUploadBytes: 64<<10 + 32000})
	_, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: append(wav, make([]byte, 128<<10)...)}, nil)
	if !errors.Is(err, ports.ErrTranscriberUnavailable) || len(api.authorizations) != 2 {
		t.Errorf("%v after %d requests", err, len(api.authorizations))
	}
	if strings.Count(log.String(), "remote provider failed") != 1 {
		t.Errorf("log: %s", log)
	}
}

func TestNewRefusesWhatCannotTranscribe(t *testing.T) {
	for name, options := range map[string]remotetranscriber.Options{
		"kind":    {Provider: ports.ProviderConfig{ID: "a", Kind: "anthropic", BaseURL: "https://x"}},
		"address": {Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: " "}},
	} {
		transcriber, err := remotetranscriber.New(options)
		coded, ok := errcode.As(err)
		if transcriber != nil || !ok || coded.Code != errcode.SettingsProviderUnsupported || coded.Params["capability"] != "transcription" ||
			!errors.Is(err, ports.ErrTranscriberUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	transcriber, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: "https://x"}, MaxUploadBytes: 1000,
	})
	if transcriber != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("tiny limit: %v", err)
	}
}

func TestAKeyWithoutAKeychainIsMissing(t *testing.T) {
	transcriber, err := remotetranscriber.New(remotetranscriber.Options{
		Provider: ports.ProviderConfig{ID: "a", Kind: "openai", BaseURL: "https://x.invalid", APIKey: "provider/a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsProviderKeyMissing {
		t.Errorf("%v", err)
	}
}

// A decoder that writes no sound means the file has none.
func TestAnEmptyDecodeIsUnreadable(t *testing.T) {
	api := &server{}
	mov := append([]byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"), make([]byte, 64)...)
	transcriber := newTranscriber(t, api, &ffmpeg{seconds: 0}, remotetranscriber.Options{})
	if _, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mov}, nil); !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Errorf("no sound: %v", err)
	}
	if len(api.authorizations) != 0 {
		t.Errorf("%d requests", len(api.authorizations))
	}
}

// A recording dropped once it was sent, as the provider found it too long,
// is logged once.
func TestARecordingDroppedAfterItsUploadIsLogged(t *testing.T) {
	log := captureLog(t)
	api := &server{answers: []func(http.ResponseWriter){
		status(200, `{"text": "words", "language": "english", "duration": 120, "segments": [{"start": 0, "end": 2, "text": "words"}]}`),
	}}
	transcriber := newTranscriber(t, api, nil, remotetranscriber.Options{})
	got, err := transcriber.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3, MaxDuration: time.Minute}, nil)
	if !errors.Is(err, ports.ErrAudioTooLong) || got.Text() != "" {
		t.Fatalf("%q %v", got.Text(), err)
	}
	line := strings.TrimSpace(log.String())
	if strings.Count(line, "\n") != 0 || !strings.Contains(line, "provider=openai") || !strings.Contains(line, "capability=transcription") ||
		strings.Contains(line, "words") {
		t.Errorf("log: %s", line)
	}
}
