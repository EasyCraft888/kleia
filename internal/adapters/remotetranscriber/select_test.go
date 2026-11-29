package remotetranscriber_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/remotetranscriber"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

const hello = `{"text": "Hello", "language": "english", "duration": 1, "segments": [{"start": 0, "end": 1, "text": "Hello"}]}`

func TestSelectAnEmptyChoiceIsNotConfigured(t *testing.T) {
	got, err := remotetranscriber.Select(ports.Settings{}, remotetranscriber.Options{})
	c, ok := errcode.As(err)
	if got != nil || !ok || c.Code != errcode.TranscriptionNotConfigured || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestSelectRefusesWhatItCannotBuild(t *testing.T) {
	providers := []ports.ProviderConfig{
		{ID: "claude", Kind: "anthropic", BaseURL: "https://claude.invalid/v1"},
		{ID: "openai", Kind: "openai", BaseURL: "https://openai.invalid/v1"},
	}
	for name, c := range map[string]struct {
		choice ports.CapabilityChoice
		code   errcode.Code
		params map[string]string
	}{
		"unknown":     {ports.CapabilityChoice{Provider: "gone"}, errcode.SettingsUnknownProvider, map[string]string{"id": "gone"}},
		"not openai":  {ports.CapabilityChoice{Provider: "claude"}, errcode.SettingsProviderUnsupported, map[string]string{"id": "claude", "capability": "transcription"}},
		"tiny upload": {ports.CapabilityChoice{Provider: "openai"}, "", nil},
	} {
		o := remotetranscriber.Options{}
		if name == "tiny upload" {
			o.MaxUploadBytes = 1000
		}
		s := ports.Settings{Providers: providers, Transcription: ports.TranscriptionSettings{CapabilityChoice: c.choice}}
		got, err := remotetranscriber.Select(s, o)
		if got != nil || err == nil {
			t.Errorf("%s: built %v", name, got)
			continue
		}
		if c.code == "" {
			continue
		}
		coded, ok := errcode.As(err)
		if !ok || coded.Code != c.code || len(coded.Params) != len(c.params) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for k, v := range c.params {
			if coded.Params[k] != v {
				t.Errorf("%s: %v", name, coded.Params)
			}
		}
	}
}

// A switch does not move a transcription in flight: it finishes on the
// transcriber it started on, and the next one goes to the new choice.
func TestFollowingSwitchesWithoutMovingATranscriptionInFlight(t *testing.T) {
	block := make(chan struct{})
	started := make(chan struct{}, 1)
	first := &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-block
		first.ServeHTTP(w, r)
	}))
	t.Cleanup(slow.Close)
	second := &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	fast := httptest.NewServer(second)
	t.Cleanup(fast.Close)
	settings := ports.Settings{
		Providers: []ports.ProviderConfig{
			{ID: "box", Kind: "openai", BaseURL: slow.URL + "/v1", Trusted: true},
			{ID: "openai", Kind: "openai", BaseURL: fast.URL + "/v1", Trusted: true},
		},
		Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "box", Model: "whisper-1"}},
	}
	f := remotetranscriber.NewFollowing(remotetranscriber.Options{})
	if err := f.Apply(settings); err != nil {
		t.Fatal(err)
	}
	type result struct {
		tr  ports.Transcript
		err error
	}
	inFlight := make(chan result)
	go func() {
		tr, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
		inFlight <- result{tr, err}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the first transcription never started")
	}
	settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: "openai", Model: "whisper-1"}
	if err := f.Apply(settings); err != nil {
		t.Fatal(err)
	}
	close(block)
	if r := <-inFlight; r.err != nil || r.tr.Provider != "box" || len(second.files) != 0 {
		t.Fatalf("in flight: %+v %v, %d uploads", r.tr, r.err, len(second.files))
	}
	next, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if err != nil || next.Provider != "openai" || len(second.files) != 1 || len(first.files) != 1 {
		t.Fatalf("next: %+v %v, %d and %d uploads", next, err, len(first.files), len(second.files))
	}
}

// A choice that cannot be built fails every transcription with its code
// until one that builds is applied: nothing goes to the earlier choice,
// and no choice at all is transcription.not_configured.
func TestFollowingRefusesAChoiceItCannotBuild(t *testing.T) {
	s := &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	f := remotetranscriber.NewFollowing(remotetranscriber.Options{})
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("before Apply: %v", err)
	}
	gone := ports.Settings{Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "gone"}}}
	if err := f.Apply(gone); err == nil {
		t.Fatal("an unknown provider was applied")
	}
	_, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsUnknownProvider {
		t.Errorf("%v", err)
	}
	if err := f.Apply(ports.Settings{}); err == nil {
		t.Fatal("no choice was applied")
	}
	_, err = f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.TranscriptionNotConfigured {
		t.Errorf("no choice: %v", err)
	}
	chosen := ports.Settings{
		Providers:     []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: srv.URL + "/v1", Trusted: true}},
		Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "openai"}},
	}
	if err := f.Apply(chosen); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil); err != nil || len(s.files) != 1 {
		t.Errorf("a choice that builds: %v", err)
	}
}

// The upload limit of the settings reaches the provider's transcriber.
func TestFollowingAppliesTheUploadLimitOfTheSettings(t *testing.T) {
	s := &server{}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	f := remotetranscriber.NewFollowing(remotetranscriber.Options{})
	err := f.Apply(ports.Settings{
		Providers: []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: srv.URL + "/v1"}},
		Transcription: ports.TranscriptionSettings{
			CapabilityChoice: ports.CapabilityChoice{Provider: "openai", Model: "whisper-1"}, MaxUploadMiB: 1,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	big := append(bytes.Clone(mp3), make([]byte, 2<<20)...)
	_, err = f.Transcribe(context.Background(), ports.TranscribeRequest{Data: big}, nil)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.TranscriptionFileTooLarge || c.Params["limit"] != "1" || len(s.files) != 0 {
		t.Errorf("%v, %d uploads", err, len(s.files))
	}
}

// With a system ffmpeg, a WebM the provider takes as it is goes as its
// sound alone: the picture never leaves the computer.
func TestAVideoContainerIsDecodedToSoundWithASystemFFmpeg(t *testing.T) {
	webm := append([]byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00\x42\x82\x84webm"), make([]byte, 2048)...)
	s := &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	tr := newTranscriber(t, s, &ffmpeg{seconds: 2}, remotetranscriber.Options{})
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: webm}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.files) != 1 || bytes.Equal(s.files[0], webm) || !bytes.HasPrefix(s.files[0], []byte("RIFF")) ||
		got.Decoder != remotetranscriber.Decoder || got.Provider != "openai" {
		t.Errorf("upload %q…, %+v", s.files[0][:min(4, len(s.files[0]))], got)
	}
	// Without it, the WebM goes as it is.
	s = &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	tr = newTranscriber(t, s, nil, remotetranscriber.Options{})
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: webm}, nil); err != nil || !bytes.Equal(s.files[0], webm) {
		t.Errorf("without ffmpeg: %v", err)
	}
}

// A remote choice needs a consent given for the provider's address: a
// hand-written choice has none, and a provider moved since the consent is
// another address.
func TestCheckRequiresAConsentForTheAddress(t *testing.T) {
	at := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	choice := ports.CapabilityChoice{Provider: "box", Model: "whisper-1"}
	for name, c := range map[string]struct {
		baseURL, consentedTo string
		consentedAt          time.Time
		trusted              bool
		refused              bool
	}{
		"hand-written, remote":        {"https://box.invalid/v1", "", time.Time{}, false, true},
		"moved from localhost":        {"https://box.invalid/v1", "http://localhost:8000/v1", at, false, true},
		"consented to this address":   {"https://box.invalid/v1", "https://box.invalid/v1", at, false, false},
		"on this computer":            {"http://localhost:8000/v1", "", time.Time{}, false, false},
		"trusted, on the network":     {"http://192.168.1.20:8000/v1", "", time.Time{}, true, false},
		"address but no consent date": {"https://box.invalid/v1", "https://box.invalid/v1", time.Time{}, false, true},
	} {
		s := ports.Settings{
			Providers: []ports.ProviderConfig{{ID: "box", Kind: "openai", BaseURL: c.baseURL, Trusted: c.trusted}},
			Transcription: ports.TranscriptionSettings{
				CapabilityChoice: choice, ConsentedAt: c.consentedAt, ConsentedTo: c.consentedTo,
			},
		}
		err := remotetranscriber.Check(s)
		coded, ok := errcode.As(err)
		switch {
		case c.refused && (!ok || coded.Code != errcode.SettingsConsentRequired || coded.Params["id"] != "box" ||
			!errors.Is(err, ports.ErrTranscriberUnavailable)):
			t.Errorf("%s: %v", name, err)
		case !c.refused && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		}
		f := remotetranscriber.NewFollowing(remotetranscriber.Options{})
		if applyErr := f.Apply(s); (applyErr != nil) != c.refused {
			t.Errorf("%s: Apply: %v", name, applyErr)
		}
	}
}

// Refresh reads the settings once the previous switch is done: the
// transcriber ends on the last ones read.
func TestFollowingRefreshEndsOnTheLastSettings(t *testing.T) {
	s := &server{answers: []func(http.ResponseWriter){status(200, hello)}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	f := remotetranscriber.NewFollowing(remotetranscriber.Options{})
	var mu sync.Mutex
	current := ports.Settings{Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "gone"}}}
	read := func() ports.Settings {
		mu.Lock()
		defer mu.Unlock()
		return current
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = f.Refresh(read)
		}()
	}
	mu.Lock()
	current = ports.Settings{
		Providers:     []ports.ProviderConfig{{ID: "openai", Kind: "openai", BaseURL: srv.URL + "/v1", Trusted: true}},
		Transcription: ports.TranscriptionSettings{CapabilityChoice: ports.CapabilityChoice{Provider: "openai"}},
	}
	mu.Unlock()
	wg.Wait()
	if err := f.Refresh(read); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil); err != nil || len(s.files) != 1 {
		t.Errorf("%v", err)
	}
}

// toolkitSender is the Kleia toolkit's sender: it keeps what it was
// given and answers hello.
type toolkitSender struct {
	at     []ports.ToolkitSettings
	models []string
	pieces [][]remotetranscriber.Piece
	fail   error
}

func (s *toolkitSender) build(t ports.ToolkitSettings, model string) remotetranscriber.Sender {
	s.at, s.models = append(s.at, t), append(s.models, model)
	return s
}

func (s *toolkitSender) Send(_ context.Context, pieces []remotetranscriber.Piece, _ ports.TranscribeRequest, progress func(int)) (ports.Transcript, error) {
	s.pieces = append(s.pieces, pieces)
	if s.fail != nil {
		return ports.Transcript{}, s.fail
	}
	progress(100)
	return ports.Transcript{Language: "en", Duration: time.Second,
		Segments: []ports.TranscriptSegment{{End: time.Second, Text: "Hello"}}, Provider: "the gateway"}, nil
}

// The Kleia toolkit (ADR 0065, 0084) goes through the sender Options.Toolkit
// builds for its endpoint, naming no model even when the choice saved one
// (only the gateway knows its model, ADR 0084): a long file
// whole whatever the upload limit, a video as its sound alone decoded to
// FLAC, in one piece.
func TestFollowingTranscribesOnTheToolkit(t *testing.T) {
	sender := &toolkitSender{}
	ff := &ffmpeg{seconds: 900}
	f := remotetranscriber.NewFollowing(remotetranscriber.Options{Locator: ff, Runner: ff, Toolkit: sender.build})
	settings := ports.Settings{
		Toolkit: ports.ToolkitSettings{URL: "http://127.0.0.1:8765"},
		Transcription: ports.TranscriptionSettings{
			CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit, Model: "Systran/faster-whisper-small"}, MaxUploadMiB: 1,
		},
	}
	if err := remotetranscriber.Check(settings); err != nil {
		t.Fatal(err)
	}
	if err := f.Apply(settings); err != nil {
		t.Fatal(err)
	}
	if len(sender.models) != 1 || sender.models[0] != "" || sender.at[0].URL != "http://127.0.0.1:8765" {
		t.Fatalf("built for %v %v", sender.at, sender.models)
	}
	big := append(bytes.Clone(mp3), make([]byte, 2<<20)...)
	got, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: big}, nil)
	if err != nil || got.Provider != ports.KleiaToolkit || got.Decoder != "" || len(sender.pieces) != 1 ||
		len(sender.pieces[0]) != 1 || !bytes.Equal(sender.pieces[0][0].Data, big) || sender.pieces[0][0].Format != "mp3" {
		t.Fatalf("%+v %v, %d sends", got, err, len(sender.pieces))
	}
	// A WebM goes as its sound alone, fifteen minutes of FLAC in one piece.
	webm := append([]byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00\x42\x82\x84webm"), make([]byte, 2048)...)
	got, err = f.Transcribe(context.Background(), ports.TranscribeRequest{Data: webm}, nil)
	if err != nil || len(sender.pieces) != 2 || len(sender.pieces[1]) != 1 {
		t.Fatalf("%v, %d sends", err, len(sender.pieces))
	}
	p := sender.pieces[1][0]
	if !bytes.HasPrefix(p.Data, []byte("fLaC")) || p.Format != "flac" || p.Duration != 15*time.Minute ||
		got.Decoder != remotetranscriber.Decoder || got.Duration != 15*time.Minute {
		t.Errorf("piece %s %s, transcript %+v", p.Format, p.Duration, got)
	}
	// A failure of the sender is logged once, with its code.
	logs := captureLog(t)
	sender.fail = errcode.Wrap(errcode.SettingsProviderUnreachable, ports.ErrTranscriberUnavailable, "id", ports.KleiaToolkit)
	if _, err := f.Transcribe(context.Background(), ports.TranscribeRequest{Data: mp3}, nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("failure: %v", err)
	}
	if n := strings.Count(logs.String(), "transcription: remote provider failed"); n != 1 ||
		!strings.Contains(logs.String(), "code=settings.provider_unreachable") {
		t.Errorf("logged %d times: %s", n, logs)
	}
}

// Without a toolkit client, the toolkit cannot transcribe.
func TestSelectTheToolkitWithoutAClientIsUnsupported(t *testing.T) {
	_, err := remotetranscriber.Select(ports.Settings{Transcription: ports.TranscriptionSettings{
		CapabilityChoice: ports.CapabilityChoice{Provider: ports.KleiaToolkit},
	}}, remotetranscriber.Options{})
	if c, ok := errcode.As(err); !ok || c.Code != errcode.SettingsProviderUnsupported || c.Params["capability"] != "transcription" {
		t.Errorf("%v", err)
	}
}

// Off loopback, the toolkit needs the transcription consent for its
// address (E45-7: one given for "<URL>/v1" before is asked again), unless
// it is trusted.
func TestCheckTheToolkitOffLoopback(t *testing.T) {
	at := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	choice := ports.CapabilityChoice{Provider: ports.KleiaToolkit}
	for name, c := range map[string]struct {
		toolkit     ports.ToolkitSettings
		consentedTo string
		refused     bool
	}{
		"the default":         {ports.ToolkitSettings{}, "", false},
		"remote, no consent":  {ports.ToolkitSettings{URL: "http://192.168.1.20:8765"}, "", true},
		"remote, consented":   {ports.ToolkitSettings{URL: "http://192.168.1.20:8765"}, "http://192.168.1.20:8765", false},
		"remote, former /v1":  {ports.ToolkitSettings{URL: "http://192.168.1.20:8765"}, "http://192.168.1.20:8765/v1", true},
		"remote, other place": {ports.ToolkitSettings{URL: "http://192.168.1.30:8765"}, "http://192.168.1.20:8765", true},
		"remote, trusted":     {ports.ToolkitSettings{URL: "http://192.168.1.20:8765", Trusted: true}, "", false},
	} {
		s := ports.Settings{Toolkit: c.toolkit, Transcription: ports.TranscriptionSettings{
			CapabilityChoice: choice, ConsentedAt: at, ConsentedTo: c.consentedTo,
		}}
		err := remotetranscriber.Check(s)
		coded, ok := errcode.As(err)
		switch {
		case c.refused && (!ok || coded.Code != errcode.SettingsConsentRequired || coded.Params["id"] != ports.KleiaToolkit):
			t.Errorf("%s: %v", name, err)
		case !c.refused && err != nil:
			t.Errorf("%s: refused: %v", name, err)
		}
	}
}
