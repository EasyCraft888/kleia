package acceptance_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/providers/cassette"
	"github.com/easycraft/kleia/internal/ports"
)

// Remote transcription steps (E38-2): the remote transcriber, reached
// through its seam (remote_transcription_seam_test.go), driven through the
// transcription port. The provider is an in-order queue of hand-written
// cassettes, one per request, which keeps what each request carried; the
// system ffmpeg is a fake locator and runner writing silent 16 kHz mono WAV
// as long as the recording. No network, no real ffmpeg.

// magic is the start of a file of each format: what Kleia recognises a
// format by.
var magic = map[string]string{
	"MP3":  "ID3\x04\x00\x00\x00\x00\x00\x00",
	"M4A":  "\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00",
	"WAV":  "RIFF\x24\x00\x00\x00WAVEfmt ",
	"OGG":  "OggS\x00\x02\x00\x00",
	"FLAC": "fLaC\x00\x00\x00\x22",
	"WebM": "\x1a\x45\xdf\xa3\x01\x00\x00\x00webm",
	"MP4":  "\x00\x00\x00\x18ftypisom\x00\x00\x02\x00",
	"MOV":  "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00",
}

// remoteCassettes is where the provider's answers are.
var remoteCassettes = filepath.Join("..", "adapters", "remotetranscriber", "testdata", "handwritten")

type remoteWorld struct {
	provider ports.ProviderConfig
	model    string
	keychain map[ports.SecretRef]string
	client   *http.Client
	queue    *answerQueue
	ffmpeg   *fakeFFmpeg
	files    map[string][]byte
	language string
	limit    time.Duration

	mu         sync.Mutex
	progress   []int
	transcript ports.Transcript
	err        error
}

func (w *remoteWorld) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if v, ok := w.keychain[ref]; ok {
		return v, nil
	}
	return "", ports.ErrSecretNotFound
}

// upload is what one request to the provider carried.
type upload struct {
	method, path, auth   string
	address              string // scheme, host and path
	model, format, lang  string
	fileName             string
	fileSum              [sha256.Size]byte
	fileSize             int
	wavRate, wavChannels int
	wavBits              int
	wavSeconds           float64
	isWAV                bool
	// isFLAC and flacSeconds read a FLAC file's STREAMINFO (E45-4).
	isFLAC              bool
	flacRate, flacChans int
	flacSeconds         float64
}

// answerQueue is the provider: request i gets the cassette i, and keeps
// what it carried. The request blockAt (1-based, 0: none) waits for its
// context instead, and says so on arrived.
type answerQueue struct {
	mu       sync.Mutex
	answers  []string
	requests []upload
	blockAt  int
	arrived  chan struct{}
}

func (q *answerQueue) uploads() []upload {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]upload(nil), q.requests...)
}

func (q *answerQueue) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("provider: reading the request: %w", err)
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	u, err := readUpload(req, body)
	if err != nil {
		return nil, err
	}
	q.mu.Lock()
	q.requests = append(q.requests, u)
	n := len(q.requests)
	block := n == q.blockAt
	var answer string
	if n <= len(q.answers) {
		answer = q.answers[n-1]
	}
	q.mu.Unlock()
	if block {
		close(q.arrived)
		<-req.Context().Done()
		return nil, req.Context().Err() //nolint:wrapcheck // the transport's own cancellation, as net/http returns it
	}
	if answer == "" {
		return nil, fmt.Errorf("provider: no answer left for the request %d (a retry?)", n)
	}
	path := filepath.Join(remoteCassettes, answer+".cassette")
	resp, err := (&cassette.Transport{Path: path}).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("provider: %w", err)
	}
	return resp, nil
}

// readUpload reads the multipart form of a transcription request.
func readUpload(req *http.Request, body []byte) (upload, error) {
	u := upload{
		method: req.Method, path: req.URL.Path, auth: req.Header.Get("Authorization"),
		address: req.URL.Scheme + "://" + req.URL.Host + req.URL.Path,
	}
	r, err := (&http.Request{Header: req.Header, Body: io.NopCloser(bytes.NewReader(body))}).MultipartReader()
	if err != nil {
		return u, fmt.Errorf("provider: the request is not a multipart form: %w", err)
	}
	for {
		part, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			return u, nil
		}
		if err != nil {
			return u, fmt.Errorf("provider: reading the form: %w", err)
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return u, fmt.Errorf("provider: reading the form: %w", err)
		}
		switch part.FormName() {
		case "model":
			u.model = string(data)
		case "response_format":
			u.format = string(data)
		case "language":
			u.lang = string(data)
		case "file":
			u.fileName, u.fileSum, u.fileSize = part.FileName(), sha256.Sum256(data), len(data)
			u.wavRate, u.wavChannels, u.wavBits, u.wavSeconds, u.isWAV = wavInfo(data)
			u.flacRate, u.flacChans, u.flacSeconds, u.isFLAC = flacInfo(data)
		}
	}
}

// wavInfo reads a RIFF WAVE file: its format, and how long its data lasts,
// counted from the bytes that are there.
func wavInfo(b []byte) (rate, channels, bits int, seconds float64, ok bool) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, 0, 0, 0, false
	}
	for off := 12; off+8 <= len(b); {
		id, size := string(b[off:off+4]), int(binary.LittleEndian.Uint32(b[off+4:off+8]))
		body := off + 8
		switch id {
		case "fmt ":
			if body+16 > len(b) {
				return 0, 0, 0, 0, false
			}
			channels = int(binary.LittleEndian.Uint16(b[body+2:]))
			rate = int(binary.LittleEndian.Uint32(b[body+4:]))
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
		case "data":
			perSecond := rate * channels * bits / 8
			if perSecond == 0 {
				return 0, 0, 0, 0, false
			}
			return rate, channels, bits, float64(len(b)-body) / float64(perSecond), true
		}
		off = body + size + size%2
	}
	return 0, 0, 0, 0, false
}

// flacInfo reads the STREAMINFO of a FLAC file: its rate, channels and
// length.
func flacInfo(b []byte) (rate, channels int, seconds float64, ok bool) {
	if len(b) < 8+34 || string(b[:4]) != "fLaC" || b[4]&0x7f != 0 {
		return 0, 0, 0, false
	}
	v := binary.BigEndian.Uint64(b[18:26])
	rate, channels = int(v>>44), int((v>>41)&0x7)+1 //nolint:gosec // 20 and 3 bits
	if rate == 0 {
		return 0, 0, 0, false
	}
	return rate, channels, float64(v&(1<<36-1)) / float64(rate), true
}

// silentFLAC is d of silence, 16 kHz mono, as far as the STREAMINFO of a
// FLAC file tells (what Kleia reads of it; no frame follows).
func silentFLAC(d time.Duration) []byte {
	b := make([]byte, 8+34)
	copy(b, "fLaC")
	b[4], b[7] = 0x80, 34 // the last block, STREAMINFO, 34 bytes
	samples := uint64(d.Seconds() * 16000)
	binary.BigEndian.PutUint64(b[18:], 16000<<44|15<<36|samples)
	return b
}

// silentWAV is d of silence, 16 kHz mono s16le, as ffmpeg writes it.
func silentWAV(d time.Duration) []byte {
	samples := int(d.Seconds() * 16000)
	data := samples * 2
	b := make([]byte, 44+data)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+data)) //nolint:gosec // a test recording, far below 4 GiB
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], 32000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data)) //nolint:gosec // a test recording, far below 4 GiB
	return b
}

// fakeFFmpeg is the system ffmpeg: a locator that finds it when it is
// installed, and a runner that writes the recording's length of silence
// to the output, the last argument (a file, or "-" / "pipe:…" for the
// standard output), cut at "-t" when it is given: a WAV file, or a FLAC
// one for "-f flac".
type fakeFFmpeg struct {
	installed bool
	path      string
	duration  time.Duration // of the recording being transcribed
	mu        sync.Mutex
	runs      int
}

func (f *fakeFFmpeg) Locate(name string) (string, error) {
	if name == "ffmpeg" && f.installed {
		return f.path, nil
	}
	return "", fmt.Errorf("%s: %w", name, ports.ErrBinaryMissing)
}

func (f *fakeFFmpeg) Run(ctx context.Context, req ports.ProcessRequest) (ports.ProcessResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.ProcessResult{}, err //nolint:wrapcheck // the caller's own cancellation
	}
	if req.Path != f.path || len(req.Args) == 0 {
		return ports.ProcessResult{ExitCode: 1, Stderr: []byte("not ffmpeg, or no output")}, nil
	}
	f.mu.Lock()
	f.runs++
	f.mu.Unlock()
	d := f.duration
	for i, a := range req.Args[:len(req.Args)-1] {
		if a == "-t" {
			if cut, ok := ffmpegDuration(req.Args[i+1]); ok && cut < d {
				d = cut
			}
		}
	}
	wav := silentWAV(d)
	if len(req.Args) > 1 && req.Args[len(req.Args)-2] == "flac" {
		wav = silentFLAC(d)
	}
	out := req.Args[len(req.Args)-1]
	if out == "-" || strings.HasPrefix(out, "pipe:") {
		limit := req.MaxOutput
		if limit == 0 {
			limit = ports.DefaultMaxOutput
		}
		if len(wav) > limit {
			return ports.ProcessResult{Stdout: wav[:limit], Truncated: true}, nil
		}
		return ports.ProcessResult{Stdout: wav}, nil
	}
	if !filepath.IsAbs(out) && req.Dir != "" {
		out = filepath.Join(req.Dir, out)
	}
	if err := os.WriteFile(out, wav, 0o600); err != nil {
		return ports.ProcessResult{}, fmt.Errorf("fake ffmpeg: %w", err)
	}
	return ports.ProcessResult{}, nil
}

// endedWith is how the transcription ended, for a failure message.
func endedWith(err error) string {
	if err == nil {
		return "none"
	}
	return err.Error()
}

// ffmpegDuration reads a duration as ffmpeg takes it: seconds, or
// [HH:]MM:SS[.m].
func ffmpegDuration(s string) (time.Duration, bool) {
	var total float64
	for _, part := range strings.Split(s, ":") {
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return 0, false
		}
		total = total*60 + v
	}
	return time.Duration(total * float64(time.Second)), true
}

// closedAddress is a local address nothing listens on any more.
func closedAddress() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("listening: %w", err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		return "", fmt.Errorf("closing: %w", err)
	}
	return addr, nil
}

var rmw *remoteWorld

func initRemoteTranscription(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		rmw = nil
		return ctx, nil
	})
	world := func() (*remoteWorld, error) {
		if rmw == nil {
			return nil, errors.New("no transcription provider: the scenario declares it first")
		}
		return rmw, nil
	}

	// The provider, the system and the recording.
	step(sc, `^the transcription runs on the model "([^"]+)" of the OpenAI-compatible provider "([^"]+)", whose key "([^"]+)" is in the keychain$`, func(model, id, key string) {
		base := "http://" + id + ".replay.invalid/v1"
		if id == "groq" {
			base = "http://api.groq.replay.invalid/openai/v1"
		}
		ref := ports.SecretRef("provider/" + id)
		q := &answerQueue{arrived: make(chan struct{})}
		rmw = &remoteWorld{
			provider: ports.ProviderConfig{ID: id, Kind: "openai", BaseURL: base, APIKey: ref},
			model:    model,
			keychain: map[ports.SecretRef]string{ref: key},
			queue:    q,
			client:   &http.Client{Transport: q},
			ffmpeg:   &fakeFFmpeg{path: filepath.Join(os.TempDir(), "kleia-system", "bin", "ffmpeg")},
			files:    map[string][]byte{},
		}
	})
	step(sc, `^a system ffmpeg is installed$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.ffmpeg.installed = true
		return nil
	})
	step(sc, `^no ffmpeg is installed on the system$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.ffmpeg.installed = false
		return nil
	})
	step(sc, `^the user has "([^"]+)", an? (MP3|M4A|WAV|OGG|FLAC|WebM|MP4|MOV) (?:recording|video) of (\d+) (seconds|minutes), (\d+) (KiB|MiB)$`,
		func(name, format string, length int, unit string, size int, sizeUnit string) error {
			w, err := world()
			if err != nil {
				return err
			}
			d := time.Duration(length) * time.Second
			if unit == "minutes" {
				d = time.Duration(length) * time.Minute
			}
			n := size << 10
			if sizeUnit == "MiB" {
				n = size << 20
			}
			data := make([]byte, n)
			copy(data, magic[format]+"kleia synthetic "+format)
			w.files[name] = data
			w.ffmpeg.duration = d
			return nil
		})
	step(sc, `^the user asks for the language "([^"]+)"$`, func(lang string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.language = lang
		return nil
	})
	step(sc, `^the transcription is limited to (\d+) minutes$`, func(minutes int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.limit = time.Duration(minutes) * time.Minute
		return nil
	})
	step(sc, `^the provider answers in order:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, row := range table.Rows[1:] {
			name := row.Cells[0].Value
			if _, err := os.Stat(filepath.Join(remoteCassettes, name+".cassette")); err != nil {
				return fmt.Errorf("cassette %s: %w", name, err)
			}
			w.queue.answers = append(w.queue.answers, name)
		}
		return nil
	})
	step(sc, `^the key of the provider is not in the keychain$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.keychain = map[ports.SecretRef]string{}
		return nil
	})
	step(sc, `^the provider does not answer at its address$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		addr, err := closedAddress()
		if err != nil {
			return err
		}
		w.provider.BaseURL = "http://" + addr + "/v1"
		w.client = &http.Client{Timeout: 5 * time.Second}
		return nil
	})
	step(sc, `^the provider "([^"]+)" is of the kind "([^"]+)"$`, func(_, kind string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.provider.Kind = kind
		return nil
	})
	step(sc, `^the provider "([^"]+)" has no address$`, func(string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.provider.BaseURL = ""
		return nil
	})

	// Transcribing.
	// start builds the transcriber; one refused (New's error) is how the
	// transcription ended, kept in w.err, and tr is nil.
	start := func(w *remoteWorld, name string) (ports.Transcriber, ports.TranscribeRequest, error) {
		data, ok := w.files[name]
		if !ok {
			return nil, ports.TranscribeRequest{}, fmt.Errorf("no recording %q", name)
		}
		tr, refused := newRemoteTranscriber(remoteTranscriberOptions{
			Provider: w.provider, Model: w.model, Secrets: w, HTTP: w.client,
			Locator: w.ffmpeg, Runner: w.ffmpeg,
		})
		w.err = refused
		if refused != nil {
			tr = nil
		}
		return tr, ports.TranscribeRequest{Data: data, Language: w.language, MaxDuration: w.limit}, nil
	}
	report := func(w *remoteWorld) func(int) {
		return func(p int) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.progress = append(w.progress, p)
		}
	}
	step(sc, `^Kleia transcribes "([^"]+)" on the provider$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		tr, req, err := start(w, name)
		if err != nil {
			return err
		}
		if tr == nil {
			return nil // refused before transcribing: the Then steps say how
		}
		w.transcript, w.err = tr.Transcribe(ctx, req, report(w))
		return nil
	})
	step(sc, `^Kleia transcribes "([^"]+)" on the provider and the user stops it while the chunk (\d+) is being sent$`, func(ctx context.Context, name string, chunk int) error {
		w, err := world()
		if err != nil {
			return err
		}
		tr, req, err := start(w, name)
		if err != nil {
			return err
		}
		if tr == nil {
			return nil // refused before transcribing: the Then steps say how
		}
		w.queue.blockAt = chunk
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		done := make(chan struct{})
		go func() {
			defer close(done)
			t, err := tr.Transcribe(ctx, req, report(w))
			w.mu.Lock()
			w.transcript, w.err = t, err
			w.mu.Unlock()
		}()
		select {
		case <-w.queue.arrived:
			cancel()
		case <-done:
			return nil // ended before the chunk: the Then steps say how
		case <-time.After(30 * time.Second):
			return fmt.Errorf("the chunk %d was never sent", chunk)
		}
		select {
		case <-done:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("the transcription did not stop once cancelled")
		}
	})

	// What the provider received.
	step(sc, `^the transcription provider received (\d+) requests? at "([^"]+)", authorised with "([^"]+)", for the model "([^"]+)"$`, func(n int, path, key, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		if len(ups) != n {
			return fmt.Errorf("the provider received %d requests, want %d (error: %s)", len(ups), n, endedWith(w.err))
		}
		for i, u := range ups {
			if u.method != http.MethodPost || u.path != path || u.auth != "Bearer "+key || u.model != model {
				return fmt.Errorf("request %d: %s %s, authorised %q, model %q", i+1, u.method, u.path, u.auth, u.model)
			}
		}
		return nil
	})
	step(sc, `^nothing was sent to the transcription provider$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if n := len(w.queue.uploads()); n != 0 {
			return fmt.Errorf("the provider received %d requests", n)
		}
		return nil
	})
	step(sc, `^the upload was the bytes of "([^"]+)" as they are, named as a "([^"]+)" file$`, func(name, ext string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		if len(ups) != 1 {
			return fmt.Errorf("%d uploads, want 1 (error: %s)", len(ups), endedWith(w.err))
		}
		if ups[0].fileSum != sha256.Sum256(w.files[name]) {
			return fmt.Errorf("the upload is %d bytes, not the %d of %s", ups[0].fileSize, len(w.files[name]), name)
		}
		if got := strings.ToLower(filepath.Ext(ups[0].fileName)); got != "."+ext {
			return fmt.Errorf("the upload is named %q, want a .%s file", ups[0].fileName, ext)
		}
		return nil
	})
	step(sc, `^no upload holds the bytes of "([^"]+)"$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(w.files[name])
		for i, u := range w.queue.uploads() {
			if u.fileSum == sum {
				return fmt.Errorf("the upload %d is %s as it is", i+1, name)
			}
		}
		return nil
	})
	step(sc, `^the uploads were WAV files of 16 kHz mono, lasting in order:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		rows := table.Rows[1:]
		if len(ups) != len(rows) {
			return fmt.Errorf("%d uploads, want %d (error: %s)", len(ups), len(rows), endedWith(w.err))
		}
		for i, row := range rows {
			want, err := strconv.ParseFloat(row.Cells[0].Value, 64)
			if err != nil {
				return fmt.Errorf("seconds: %w", err)
			}
			u := ups[i]
			if !u.isWAV || u.wavRate != 16000 || u.wavChannels != 1 || u.wavBits != 16 {
				return fmt.Errorf("upload %d (%q) is not a 16 kHz mono 16-bit WAV: wav %v, %d Hz, %d channels, %d bits",
					i+1, u.fileName, u.isWAV, u.wavRate, u.wavChannels, u.wavBits)
			}
			if math.Abs(u.wavSeconds-want) > 0.01 {
				return fmt.Errorf("upload %d lasts %.3f s, want %.0f s", i+1, u.wavSeconds, want)
			}
		}
		return nil
	})
	step(sc, `^every upload asked for "([^"]+)"$`, func(format string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		if len(ups) == 0 {
			return fmt.Errorf("nothing was uploaded (error: %s)", endedWith(w.err))
		}
		for i, u := range ups {
			if u.format != format {
				return fmt.Errorf("upload %d asked for %q", i+1, u.format)
			}
		}
		return nil
	})
	step(sc, `^the first upload asked for "([^"]+)" and every later one for "([^"]+)"$`, func(first, later string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		if len(ups) < 2 {
			return fmt.Errorf("%d uploads (error: %s)", len(ups), endedWith(w.err))
		}
		if ups[0].format != first {
			return fmt.Errorf("the first upload asked for %q", ups[0].format)
		}
		for i, u := range ups[1:] {
			if u.format != later {
				return fmt.Errorf("upload %d asked for %q", i+2, u.format)
			}
		}
		return nil
	})
	step(sc, `^every upload asked for the language "([^"]+)"$`, func(lang string) error {
		w, err := world()
		if err != nil {
			return err
		}
		ups := w.queue.uploads()
		if len(ups) == 0 {
			return fmt.Errorf("nothing was uploaded (error: %s)", endedWith(w.err))
		}
		for i, u := range ups {
			if u.lang != lang {
				return fmt.Errorf("upload %d asked for the language %q", i+1, u.lang)
			}
		}
		return nil
	})

	// What Kleia got.
	step(sc, `^the transcript Kleia got has the segments:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the transcription failed: %w", w.err)
		}
		rows := table.Rows[1:]
		got := w.transcript.Segments
		if len(got) != len(rows) {
			return fmt.Errorf("%d segments, want %d: %+v", len(got), len(rows), got)
		}
		for i, row := range rows {
			start, err := strconv.ParseFloat(row.Cells[0].Value, 64)
			if err != nil {
				return fmt.Errorf("start: %w", err)
			}
			end, err := strconv.ParseFloat(row.Cells[1].Value, 64)
			if err != nil {
				return fmt.Errorf("end: %w", err)
			}
			s := got[i]
			if s.Start != seconds(start) || s.End != seconds(end) || strings.TrimSpace(s.Text) != row.Cells[2].Value {
				return fmt.Errorf("segment %d is [%s, %s] %q, want [%.1fs, %.1fs] %q",
					i+1, s.Start, s.End, s.Text, start, end, row.Cells[2].Value)
			}
		}
		return nil
	})
	step(sc, `^the transcript Kleia got says the language is "([^"]*)" and lasts (\d+) seconds$`, func(lang string, secs int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the transcription failed: %w", w.err)
		}
		if w.transcript.Language != lang {
			return fmt.Errorf("language %q, want %q", w.transcript.Language, lang)
		}
		if got := int(math.Round(w.transcript.Duration.Seconds())); got != secs {
			return fmt.Errorf("lasts %s, want %d s", w.transcript.Duration, secs)
		}
		return nil
	})
	step(sc, `^the progress rose once per chunk sent: (.+) percent$`, func(list string) error {
		w, err := world()
		if err != nil {
			return err
		}
		var want []int
		for _, s := range regexp.MustCompile(`\d+`).FindAllString(list, -1) {
			v, _ := strconv.Atoi(s)
			want = append(want, v)
		}
		w.mu.Lock()
		got := append([]int(nil), w.progress...)
		w.mu.Unlock()
		for len(got) > 0 && got[0] == 0 {
			got = got[1:] // the start, before any chunk
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("progress %v, want %v (error: %s)", w.progress, want, endedWith(w.err))
		}
		return nil
	})
	step(sc, `^no transcript text is returned$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if text := w.transcript.Text(); text != "" {
			return fmt.Errorf("the transcript says %q", text)
		}
		return nil
	})

	// How it failed.
	step(sc, `^the transcription is refused with the code "([^"]+)" and the parameters "([^"]*)"$`, func(code, params string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err == nil {
			return errors.New("the transcription succeeded")
		}
		coded, ok := errcode.As(w.err)
		if !ok {
			return fmt.Errorf("an error without a code, want %s: %w", code, w.err)
		}
		if string(coded.Code) != code || fmt.Sprint(coded.Params) != fmt.Sprint(parameters(params)) {
			return fmt.Errorf("code %s %v, want %s %v", coded.Code, coded.Params, code, parameters(params))
		}
		return nil
	})
	step(sc, `^the failure is still a failure of the transcription$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		for _, sentinel := range []error{
			ports.ErrTranscriberUnavailable, ports.ErrAudioUnreadable, ports.ErrLanguageUnsupported, ports.ErrAudioTooLong,
		} {
			if errors.Is(w.err, sentinel) {
				return nil
			}
		}
		return fmt.Errorf("the failure carries no error of the transcription port: %s", endedWith(w.err))
	})
	outcomes := map[string]error{
		"unavailable":          ports.ErrTranscriberUnavailable,
		"language unsupported": ports.ErrLanguageUnsupported,
		"audio too long":       ports.ErrAudioTooLong,
		"audio unreadable":     ports.ErrAudioUnreadable,
	}
	step(sc, `^the transcription fails as (unavailable|language unsupported|audio too long|audio unreadable)$`, func(outcome string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, outcomes[outcome]) {
			return fmt.Errorf("the transcription ended with %s, want %s", endedWith(w.err), endedWith(outcomes[outcome]))
		}
		return nil
	})
	step(sc, `^the transcription ends as cancelled, without an error code$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if !errors.Is(w.err, context.Canceled) {
			return fmt.Errorf("the transcription ended with %s, want cancelled", endedWith(w.err))
		}
		if coded, ok := errcode.As(w.err); ok {
			return fmt.Errorf("a cancelled transcription carries the code %s", coded.Code)
		}
		return nil
	})
}
