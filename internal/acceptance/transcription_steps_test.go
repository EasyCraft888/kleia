package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/adapters/whispercpp/whispercpptest"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

// Local transcription steps (E17-12): the real whispercpp transcriber, on
// the fake whisper-cli and ffmpeg, run as processes; the runtime archives and
// the speech models come from a local server, which counts what is asked of
// it, and never from the network.

type transcriptionWorld struct {
	dir      string
	record   string
	server   *httptest.Server
	mu       sync.Mutex
	requests []string
	baseline int // requests served when the Background ended

	releases map[string]whispercpp.Release
	specs    map[string]embedmodel.Spec
	models   map[string][]byte
	env      []string
	store    *yamlconfig.Store
	settings ports.TranscriptionSettings
	language string // the language the request asks for, if any

	transcriber *whispercpp.Transcriber
	transcript  ports.Transcript
	err         error
	progress    []int
	files       map[string]string
}

var trw *transcriptionWorld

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

func initTranscription(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		trw = nil
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if trw != nil {
			trw.stop()
		}
		return ctx, nil
	})
	world := func() (*transcriptionWorld, error) {
		if trw == nil {
			return nil, errors.New("no transcription runtime: the Background declares it")
		}
		return trw, nil
	}

	step(sc, `^the transcription runtime is pinned and installed with fake executables$`, func(ctx context.Context) error {
		w, err := newTranscriptionWorld()
		if err != nil {
			return err
		}
		trw = w
		w.transcriber = w.build()
		return w.transcriber.EnsureRuntime(ctx)
	})
	step(sc, `^the speech model "([^"]+)" is installed$`, func(size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.installModel(size); err != nil {
			return err
		}
		w.baseline = w.count() // the Background ends here
		return nil
	})
	step(sc, `^the speech model "([^"]+)" is not installed$`, func(size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(w.dir, "models", w.specs[size].File)); err != nil {
			return fmt.Errorf("removing the model: %w", err)
		}
		return nil
	})
	step(sc, `^the user has a (MP3|M4A|WAV|OGG|FLAC|WebM|MP4|MOV) file "([^"]+)"$`, func(format, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.writeFile(name, magic[format]+"audio")
	})

	step(sc, `^the user transcribes "([^"]+)"$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.transcribe(ctx, name)
		return nil
	})
	step(sc, `^the user transcribes "([^"]+)" and cancels while it runs$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.transcribeAndCancel(ctx, name)
	})
	step(sc, `^the decoder received "([^"]+)" and produced a 16 kHz mono WAV$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the transcription failed: %w", w.err)
		}
		calls, err := whispercpptest.Calls(w.record, "ffmpeg")
		if err != nil {
			return err
		}
		data, err := os.ReadFile(w.files[name])
		if err != nil {
			return err
		}
		// The bytes of the file, in a copy of the transcriber's own.
		if len(calls) != 1 || calls[0].Sum != whispercpptest.Sum(data) || filepath.Dir(calls[0].Input) != filepath.Dir(calls[0].Output) {
			return fmt.Errorf("the decoder ran %+v, want one run on the bytes of %s", calls, w.files[name])
		}
		whisper, err := whispercpptest.Calls(w.record, "whisper-cli")
		if err != nil {
			return err
		}
		if calls[0].Rate != 16000 || calls[0].Channels != 1 || len(whisper) != 1 || whisper[0].Rate != 16000 || whisper[0].Channels != 1 {
			return fmt.Errorf("decoder %+v, whisper %+v: want 16 kHz mono", calls, whisper)
		}
		if _, err := os.Stat(calls[0].Output); !os.IsNotExist(err) {
			return errors.New("the temporary WAV file was not removed")
		}
		return nil
	})
	step(sc, `^the transcript has the segments:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the transcription failed: %w", w.err)
		}
		rows := table.Rows[1:]
		if len(rows) != len(w.transcript.Segments) {
			return fmt.Errorf("%d segments, want %d: %+v", len(w.transcript.Segments), len(rows), w.transcript.Segments)
		}
		for i, row := range rows {
			start, _ := strconv.ParseFloat(row.Cells[0].Value, 64)
			end, _ := strconv.ParseFloat(row.Cells[1].Value, 64)
			got := w.transcript.Segments[i]
			if got.Start != seconds(start) || got.End != seconds(end) || got.Text != row.Cells[2].Value {
				return fmt.Errorf("segment %d is %+v, want %v-%v %q", i, got, start, end, row.Cells[2].Value)
			}
		}
		return nil
	})
	step(sc, `^the transcript says the language is "([^"]+)"$`, func(lang string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.transcript.Language != lang {
			return fmt.Errorf("language %q, want %q", w.transcript.Language, lang)
		}
		return nil
	})
	step(sc, `^the transcript records the decoder that was used$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.transcript.Decoder != "ffmpeg-downloaded" || w.transcript.Duration != 6*time.Second {
			return fmt.Errorf("decoder %q, duration %v", w.transcript.Decoder, w.transcript.Duration)
		}
		return nil
	})
	step(sc, `^the process ended and nothing else left the machine$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.noneRunning("whisper-cli"); err != nil {
			return err
		}
		if err := w.noneRunning("ffmpeg"); err != nil {
			return err
		}
		return w.nothingDownloaded()
	})

	initTranscriptionSettings(sc, world)
	initTranscriptionModel(sc, world)
	initTranscriptionRefusals(sc, world)
}

func initTranscriptionSettings(sc *godog.ScenarioContext, world func() (*transcriptionWorld, error)) {
	step(sc, `^the configuration file has no transcription settings$`, func(ctx context.Context) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.store = yamlconfig.New(filepath.Join(w.dir, "config.yaml"))
		_, err = w.store.Load(ctx)
		return err
	})
	step(sc, `^the transcription settings are language automatic and model size "([^"]+)"$`, func(size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if got := w.store.Current().Transcription; got != (ports.TranscriptionSettings{ModelSize: size}) {
			return fmt.Errorf("settings %+v", got)
		}
		return nil
	})
	step(sc, `^the user sets the transcription language "([^"]+)" and the model size "([^"]+)" and transcribes "([^"]+)"$`,
		func(ctx context.Context, lang, size, name string) error {
			w, err := world()
			if err != nil {
				return err
			}
			s := w.store.Current()
			s.Transcription = ports.TranscriptionSettings{Language: lang, ModelSize: size}
			if err := w.store.Save(s); err != nil {
				return err
			}
			// Kleia reads the file again at its next start: that is what runs.
			reloaded, err := yamlconfig.New(w.store.Path()).Load(ctx)
			if err != nil {
				return err
			}
			w.settings = reloaded.Transcription
			if err := w.installModel(size); err != nil {
				return err
			}
			w.transcriber = w.build()
			w.transcribe(ctx, name)
			return nil
		})
	step(sc, `^the configuration file keeps the language "([^"]+)" and the model size "([^"]+)"$`, func(ctx context.Context, lang, size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		got, err := yamlconfig.New(w.store.Path()).Load(ctx)
		if err != nil {
			return err
		}
		if got.Transcription != (ports.TranscriptionSettings{Language: lang, ModelSize: size}) {
			return fmt.Errorf("the file holds %+v", got.Transcription)
		}
		return nil
	})
	step(sc, `^whisper was run with the language "([^"]+)" and the model "([^"]+)"$`, func(lang, size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the transcription failed: %w", w.err)
		}
		calls, err := whispercpptest.Calls(w.record, "whisper-cli")
		if err != nil {
			return err
		}
		if len(calls) != 1 || calls[0].Language != lang || calls[0].Model != w.specs[size].File {
			return fmt.Errorf("whisper ran %+v, want language %s and model %s", calls, lang, w.specs[size].File)
		}
		return nil
	})
}

func initTranscriptionModel(sc *godog.ScenarioContext, world func() (*transcriptionWorld, error)) {
	step(sc, `^the transcription is refused as model missing, with its size and its source$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		var miss *ports.ModelMissingError
		if !errors.As(w.err, &miss) {
			return fmt.Errorf("the outcome is %q, want a missing model", fmt.Sprint(w.err))
		}
		spec := w.specs["small"]
		if miss.Size != spec.Size || miss.Size == 0 || miss.Source != spec.URL || miss.ModelSize != "small" {
			return fmt.Errorf("missing model %+v, want %d bytes from %s", *miss, spec.Size, spec.URL)
		}
		return nil
	})
	step(sc, `^nothing was downloaded$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.nothingDownloaded()
	})
	step(sc, `^no whisper process was started$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		calls, err := whispercpptest.Calls(w.record, "whisper-cli")
		if err != nil {
			return err
		}
		if len(calls) != 0 {
			return fmt.Errorf("whisper ran %+v", calls)
		}
		return nil
	})
	step(sc, `^the user accepts the download of the speech model "([^"]+)"$`, func(ctx context.Context, size string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.settings.ModelSize = size
		w.err = w.transcriber.Download(ctx, func(p int) { w.progress = append(w.progress, p) })
		return nil
	})
	step(sc, `^the download reported a progress rising up to 100 percent$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the download failed: %w", w.err)
		}
		if len(w.progress) < 2 || !slices.IsSorted(w.progress) || w.progress[len(w.progress)-1] != 100 {
			return fmt.Errorf("progress %v", w.progress)
		}
		return nil
	})
	step(sc, `^the downloaded model matches its pinned SHA-256$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(w.dir, "models", w.specs["small"].File))
		if err != nil {
			return fmt.Errorf("the model: %w", err)
		}
		if got := whispercpptest.Sum(data); got != w.specs["small"].SHA256 {
			return fmt.Errorf("the model hashes to %s", got)
		}
		return nil
	})
	step(sc, `^transcribing "([^"]+)" returns a transcript$`, func(ctx context.Context, name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.transcribe(ctx, name)
		if w.err != nil || len(w.transcript.Segments) == 0 {
			return fmt.Errorf("transcript %+v: %q", w.transcript, fmt.Sprint(w.err))
		}
		return nil
	})
}

func initTranscriptionRefusals(sc *godog.ScenarioContext, world func() (*transcriptionWorld, error)) {
	step(sc, `^the runtime pins are empty$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.releases = map[string]whispercpp.Release{target(): {}}
		w.transcriber = w.build()
		return nil
	})
	step(sc, `^the whisper runtime does not match its pinned SHA-256$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		rel := w.releases[target()]
		rel.Whisper.SHA256 = strings.Repeat("0f", 32) // what the server serves hashes to something else
		w.releases[target()] = rel
		w.transcriber = w.build()
		return nil
	})
	step(sc, `^the file "([^"]+)" is not audio$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.writeFile(name, "this is plain text, not audio")
	})
	step(sc, `^the language "([^"]+)" is not supported by the model$`, func(lang string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.language = lang
		return w.writeFile("memo.mp3", magic["MP3"]+"audio")
	})
	step(sc, `^the transcription is refused as (unavailable|audio unreadable|language unsupported)$`, func(outcome string) error {
		w, err := world()
		if err != nil {
			return err
		}
		want := map[string]error{
			"unavailable":          ports.ErrTranscriberUnavailable,
			"audio unreadable":     ports.ErrAudioUnreadable,
			"language unsupported": ports.ErrLanguageUnsupported,
		}[outcome]
		if !errors.Is(w.err, want) {
			return fmt.Errorf("the outcome is %q, want %q", fmt.Sprint(w.err), want.Error())
		}
		return nil
	})
	step(sc, `^no whisper process is left running$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.noneRunning("whisper-cli")
	})
	step(sc, `^no decoder process is left running$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		return w.noneRunning("ffmpeg")
	})
	step(sc, `^whisper takes a long time on "([^"]+)"$`, func(name string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.env = append(w.env, "FAKE_WHISPER_SLOW=1")
		w.transcriber = w.build()
		return w.writeFile(name, magic["MP3"]+"a long recording")
	})
	step(sc, `^the transcription ends as cancelled$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		if !errors.Is(w.err, context.Canceled) {
			return fmt.Errorf("the outcome is %q, want a cancellation", fmt.Sprint(w.err))
		}
		return nil
	})
}

func target() string { return runtime.GOOS + "_" + runtime.GOARCH }

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func newTranscriptionWorld() (*transcriptionWorld, error) {
	exe, err := whispercpptest.Build()
	if err != nil {
		return nil, fmt.Errorf("fake whisper: %w", err)
	}
	dir, err := os.MkdirTemp("", "kleia-transcription-")
	if err != nil {
		return nil, fmt.Errorf("temporary folder: %w", err)
	}
	w := &transcriptionWorld{dir: dir, record: filepath.Join(dir, "record"), files: map[string]string{},
		models: map[string][]byte{}, specs: map[string]embedmodel.Spec{}, settings: ports.TranscriptionSettings{ModelSize: "small"}}
	if err := os.MkdirAll(w.record, 0o700); err != nil {
		return nil, fmt.Errorf("record folder: %w", err)
	}
	archives := map[string][]byte{}
	for _, program := range []string{"whisper-cli", "ffmpeg"} {
		if archives[program], err = whispercpptest.Archive(exe, program, false); err != nil {
			return nil, fmt.Errorf("archive: %w", err)
		}
	}
	w.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.requests = append(w.requests, r.URL.Path)
		w.mu.Unlock()
		name := strings.TrimPrefix(r.URL.Path, "/")
		if data, ok := archives[strings.TrimSuffix(name, ".tar.gz")]; ok {
			_, _ = rw.Write(data)
			return
		}
		if data, ok := w.models[strings.TrimSuffix(strings.TrimPrefix(name, "ggml-"), ".bin")]; ok {
			_, _ = rw.Write(data)
			return
		}
		http.NotFound(rw, r)
	}))
	asset := func(program string) whispercpp.Asset {
		return whispercpp.Asset{URL: w.server.URL + "/" + program + ".tar.gz", SHA256: whispercpptest.Sum(archives[program]), Size: int64(len(archives[program]))}
	}
	w.releases = map[string]whispercpp.Release{target(): {Whisper: asset("whisper-cli"), FFmpeg: asset("ffmpeg")}}
	for _, size := range ports.TranscriptionModelSizes() {
		data := []byte("the " + size + " speech model, " + strings.Repeat("weights ", 500))
		w.models[size] = data
		w.specs[size] = embedmodel.Spec{
			ID: "whisper-" + size, URL: w.server.URL + "/ggml-" + size + ".bin", SHA256: whispercpptest.Sum(data),
			Size: int64(len(data)), File: whispercpp.ModelFile(size),
		}
	}
	return w, nil
}

// build makes the transcriber over the current pins, specs and settings.
func (w *transcriptionWorld) build() *whispercpp.Transcriber {
	// The test binary supervises the processes, as Kleia does in production
	// (procsup.RunSupervisorIfAsked in TestMain).
	self, _ := os.Executable()
	return whispercpp.New(whispercpp.Options{
		Supervisor: self,
		Root:       filepath.Join(w.dir, "runtime"), ModelsDir: filepath.Join(w.dir, "models"),
		Releases: w.releases, ModelSpecs: w.specs, Target: target(),
		Settings: func() ports.TranscriptionSettings { return w.settings },
		Env:      append([]string{"FAKE_RECORD_DIR=" + w.record}, w.env...),
	})
}

func (w *transcriptionWorld) installModel(size string) error {
	spec, ok := w.specs[size]
	if !ok {
		return fmt.Errorf("no speech model %q", size)
	}
	if err := os.MkdirAll(filepath.Join(w.dir, "models"), 0o700); err != nil {
		return fmt.Errorf("models folder: %w", err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, "models", spec.File), w.models[size], 0o600); err != nil {
		return fmt.Errorf("writing the model: %w", err)
	}
	return nil
}

func (w *transcriptionWorld) writeFile(name, content string) error {
	dir := filepath.Join(w.dir, "files")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("files folder: %w", err)
	}
	p := filepath.Join(dir, name)
	w.files[name] = p
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	return nil
}

// fixture writes an audio file of that name when the scenario has not: the
// format is the one the extension says, the fixture only; Kleia never goes by
// it.
func (w *transcriptionWorld) fixture(name string) {
	if _, ok := w.files[name]; ok {
		return
	}
	format := map[string]string{
		".mp3": "MP3", ".m4a": "M4A", ".wav": "WAV", ".ogg": "OGG", ".flac": "FLAC", ".webm": "WebM", ".mp4": "MP4", ".mov": "MOV",
	}[filepath.Ext(name)]
	_ = w.writeFile(name, magic[format]+"audio")
}

func (w *transcriptionWorld) transcribe(ctx context.Context, name string) {
	w.fixture(name)
	data, err := os.ReadFile(w.files[name])
	if err != nil {
		w.err = err
		return
	}
	w.transcript, w.err = w.transcriber.Transcribe(ctx, ports.TranscribeRequest{Data: data, Language: w.language},
		func(p int) { w.progress = append(w.progress, p) })
}

func (w *transcriptionWorld) transcribeAndCancel(ctx context.Context, name string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.transcribe(ctx, name)
	}()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if pid := whispercpptest.Pid(w.record, "whisper-cli"); pid != 0 && processAlive(pid) {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			return errors.New("whisper never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-time.After(20 * time.Second):
		return errors.New("the transcription did not stop")
	}
}

func (w *transcriptionWorld) noneRunning(program string) error {
	pid := whispercpptest.Pid(w.record, program)
	deadline := time.Now().Add(5 * time.Second)
	for pid != 0 && processAlive(pid) {
		if time.Now().After(deadline) {
			return fmt.Errorf("%s (pid %d) is still running", program, pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func (w *transcriptionWorld) count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.requests)
}

func (w *transcriptionWorld) nothingDownloaded() error {
	if n := w.count() - w.baseline; n != 0 {
		return fmt.Errorf("%d requests left the machine since the setup: %v", n, w.requests[w.baseline:])
	}
	return nil
}

func (w *transcriptionWorld) stop() {
	w.server.Close()
	_ = os.RemoveAll(w.dir)
}
