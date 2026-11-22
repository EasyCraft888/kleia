package whispercpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// Decoder is what Transcript.Decoder says for a file decoded by the ffmpeg
// this package downloads.
const Decoder = "ffmpeg-downloaded"

// sniffSize is how much of a file is read to recognise its format.
const sniffSize = 4096

// Options configure a Transcriber. Only Root and ModelsDir are required.
type Options struct {
	// Root is the folder the downloaded runtimes live in.
	Root string
	// ModelsDir is the folder of the speech models (appdirs.Dirs.Models).
	ModelsDir string
	// Settings gives the language and the model size at the time of each
	// transcription; nil means the defaults.
	Settings func() ports.TranscriptionSettings
	// Releases and ModelSpecs default to the pins of this package; tests
	// inject their own.
	Releases   map[string]Release
	ModelSpecs map[string]embedmodel.Spec
	// Target is GOOS_GOARCH; empty is the current one.
	Target string
	// Client downloads; nil is the downloader's default.
	Client *http.Client
	// Supervisor is Kleia's own executable, which supervises the processes
	// on Unix (procsup.RunSupervisorIfAsked in main); empty runs them
	// directly.
	Supervisor string
	// Env is added to the environment of the processes.
	Env []string
}

// Transcriber implements ports.Transcriber and ports.TranscriptionModels
// with whisper-cli and ffmpeg.
type Transcriber struct {
	opts     Options
	models   *embedmodel.Downloader
	runtimes *embedmodel.Downloader
	target   string

	mu sync.Mutex // one installation at a time
}

// New returns a transcriber. Nothing is downloaded until it is used.
func New(opts Options) *Transcriber {
	if opts.Releases == nil {
		opts.Releases = Releases
	}
	if opts.ModelSpecs == nil {
		opts.ModelSpecs = Models
	}
	if opts.Settings == nil {
		opts.Settings = func() ports.TranscriptionSettings { return ports.TranscriptionSettings{} }
	}
	target := opts.Target
	if target == "" {
		target = runtime.GOOS + "_" + runtime.GOARCH
	}
	return &Transcriber{
		opts: opts, target: target,
		models:   embedmodel.New(opts.ModelsDir, opts.Client),
		runtimes: embedmodel.New(filepath.Join(opts.Root, "downloads"), opts.Client),
	}
}

var (
	_ ports.Transcriber         = (*Transcriber)(nil)
	_ ports.TranscriptionModels = (*Transcriber)(nil)
)

// size is the model size of the settings.
func (t *Transcriber) size() string {
	if s := t.opts.Settings().ModelSize; s != "" {
		return s
	}
	return ports.DefaultTranscriptionModelSize
}

func (t *Transcriber) modelSpec() (embedmodel.Spec, error) {
	spec, ok := t.opts.ModelSpecs[t.size()]
	if !ok {
		return embedmodel.Spec{}, fmt.Errorf("%w: no model %q", ports.ErrTranscriberUnavailable, t.size())
	}
	return spec, nil
}

func modelPinned(s embedmodel.Spec) bool {
	return s.URL != "" && len(s.SHA256) == 64 && s.Size > 0
}

// Missing returns the model of the configured size when it is not installed.
func (t *Transcriber) Missing() *ports.ModelMissingError {
	spec, ok := t.opts.ModelSpecs[t.size()]
	if !ok || !modelPinned(spec) || t.models.Present(spec) {
		return nil // an unknown or unpinned model is not missing: it is unavailable
	}
	return &ports.ModelMissingError{ModelSize: t.size(), Size: spec.Size, Source: spec.URL}
}

// Download fetches the speech model of the configured size, the user having
// accepted it.
func (t *Transcriber) Download(ctx context.Context, progress func(percent int)) error {
	spec, err := t.modelSpec()
	if err != nil {
		return err
	}
	if !modelPinned(spec) {
		return fmt.Errorf("%w: the model %q is not pinned", ports.ErrTranscriberUnavailable, t.size())
	}
	report := monotonic(progress)
	report(0)
	_, err = t.models.Ensure(ctx, spec, func(p embedmodel.Progress) {
		if p.Total > 0 {
			report(int(min(p.Done, p.Total) * 100 / p.Total))
		}
	})
	if err != nil {
		return downloadError(err)
	}
	report(100)
	return nil
}

// downloadError maps the failure of a download: the caller's cancellation
// passes, any other is the runtime being unavailable.
func downloadError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
}

// exeName is the name of a program on this target.
func (t *Transcriber) exeName(name string) string {
	if strings.HasPrefix(t.target, "windows_") {
		return name + ".exe"
	}
	return name
}

// ensure returns the executable of an asset: extracted and verified,
// downloading and extracting it first when it is missing or does not match
// its manifest. A download that does not match its pin is refused.
func (t *Transcriber) ensure(ctx context.Context, id, program string, a Asset) (string, error) {
	if !a.pinned() {
		return "", fmt.Errorf("%w: %s is not pinned for %s", ports.ErrTranscriberUnavailable, id, t.target)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	exe := t.exeName(program)
	dir := filepath.Join(t.opts.Root, id+"-"+a.SHA256[:12])
	if p := installed(dir, exe, a.SHA256); p != "" {
		return p, nil
	}
	archive, err := t.runtimes.Ensure(ctx, archiveSpec(id, a), nil)
	if err != nil {
		return "", downloadError(err)
	}
	p, err := install(archive, dir, exe, a.SHA256)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
	}
	return p, nil
}

// EnsureRuntime downloads, extracts and verifies whisper-cli and ffmpeg when
// they are not there yet. Transcribe does it on first use; this lets the
// application do it ahead.
func (t *Transcriber) EnsureRuntime(ctx context.Context) error {
	_, _, err := t.runtime(ctx)
	return err
}

func (t *Transcriber) runtime(ctx context.Context) (whisper, ffmpeg string, err error) {
	rel, ok := t.opts.Releases[t.target]
	if !ok {
		return "", "", fmt.Errorf("%w: no runtime for %s", ports.ErrTranscriberUnavailable, t.target)
	}
	if whisper, err = t.ensure(ctx, "whisper-cli", "whisper-cli", rel.Whisper); err != nil {
		return "", "", err
	}
	if ffmpeg, err = t.ensure(ctx, "ffmpeg", "ffmpeg", rel.FFmpeg); err != nil {
		return "", "", err
	}
	return whisper, ffmpeg, nil
}

// Transcribe decodes the file to 16 kHz mono WAV, runs one whisper-cli
// process on it, and returns the segments. It never downloads the model.
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	lang, err := t.language(req)
	if err != nil {
		return ports.Transcript{}, err
	}
	in, err := checkAudio(req.Path)
	if err != nil {
		return ports.Transcript{}, err
	}
	spec, err := t.modelSpec()
	if err != nil {
		return ports.Transcript{}, err
	}
	if !modelPinned(spec) {
		return ports.Transcript{}, fmt.Errorf("%w: the model %q is not pinned", ports.ErrTranscriberUnavailable, t.size())
	}
	if miss := t.Missing(); miss != nil {
		return ports.Transcript{}, miss
	}
	whisper, ffmpeg, err := t.runtime(ctx)
	if err != nil {
		return ports.Transcript{}, err
	}
	work, err := os.MkdirTemp("", "kleia-transcribe-")
	if err != nil {
		return ports.Transcript{}, fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	report := monotonic(progress)
	report(0)
	wav := filepath.Join(work, "audio.wav")
	if err := t.run(ctx, ffmpeg, decodeArgs(in, wav), nil); err != nil {
		return ports.Transcript{}, decodeError(err)
	}
	rate, channels, duration, err := wavInfo(wav)
	if err != nil || rate != 16000 || channels != 1 {
		return ports.Transcript{}, fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errors.Join(err, errBadWAV))
	}
	out := filepath.Join(work, "transcript")
	args := []string{"-m", t.models.Path(spec), "-f", wav, "-l", lang, "-oj", "-of", out, "--print-progress"}
	err = t.run(ctx, whisper, args, func(line string) {
		if p, ok := progressOf(line); ok {
			report(p)
		}
	})
	if err != nil {
		return ports.Transcript{}, whisperError(err)
	}
	detected, segments, err := parseOutput(out + ".json")
	if err != nil {
		return ports.Transcript{}, fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
	}
	if detected == "" && lang != "auto" {
		detected = lang
	}
	report(100)
	return ports.Transcript{Language: detected, Duration: duration, Segments: segments, Decoder: Decoder}, nil
}

// language is the language to run with: the request's, else the settings',
// else "auto".
func (t *Transcriber) language(req ports.TranscribeRequest) (string, error) {
	lang := strings.ToLower(strings.TrimSpace(req.Language))
	if lang == "" {
		lang = t.opts.Settings().Language
	}
	switch {
	case lang == "" || lang == "auto":
		return "auto", nil
	case languages[lang]:
		return lang, nil
	}
	return "", fmt.Errorf("%w: %q", ports.ErrLanguageUnsupported, lang)
}

// checkAudio reads the start of the file and refuses what is not audio or
// video, by its content and never its name. It returns the path to decode.
func checkAudio(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, err)
	}
	f, err := os.Open(abs) //nolint:gosec // the file the user chose to transcribe
	if err != nil {
		return "", fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, err)
	}
	defer func() { _ = f.Close() }()
	head, err := io.ReadAll(io.LimitReader(f, sniffSize))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, err)
	}
	_, kind, ok := attachment.Detect(head)
	if !ok || (kind != ports.AttachmentAudio && kind != ports.AttachmentVideo) {
		return "", fmt.Errorf("%w: not an audio or video file", ports.ErrAudioUnreadable)
	}
	return abs, nil
}

// decodeArgs is the ffmpeg command line: the first audio track, 16 kHz mono
// 16-bit PCM in a WAV file. Only the file protocol is allowed.
func decodeArgs(in, wav string) []string {
	return []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", "file:" + in,
		"-vn", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", "-f", "wav", wav,
	}
}

// decodeError: a decoder that failed on the file means the file is not
// readable; one that could not start, or was stopped, is something else.
func decodeError(err error) error {
	switch {
	case errors.Is(err, errExit):
		return fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	return fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
}

func whisperError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
}
