package whispercpp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// Decoder is what Transcript.Decoder says for a file decoded by the ffmpeg
// this package downloads.
const Decoder = "ffmpeg-downloaded"

// sniffSize is how much of a file is looked at to recognise its format.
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
	// Local, when set, replaces the pinned downloads by programs and a model
	// already on the computer: a development setup only (the release build
	// never sets it). Nothing is downloaded or checked against a pin, and
	// the model size of the settings is ignored: the model is Local.Model.
	Local *Local
}

// Local is a transcription runtime installed by hand: absolute paths of
// whisper-cli, of ffmpeg and of a ggml speech model.
type Local struct {
	Whisper, FFmpeg, Model string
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

// Missing returns the model of the configured size when it is not
// installed, with the size of everything Download fetches: the model and
// the runtime archives not installed yet. An unknown or unpinned model, or
// a target without a pinned runtime, is not missing: it is
// ErrTranscriberUnavailable.
func (t *Transcriber) Missing() (*ports.ModelMissingError, error) {
	if t.opts.Local != nil {
		return nil, nil
	}
	spec, err := t.modelSpec()
	if err != nil {
		return nil, err
	}
	if !modelPinned(spec) {
		return nil, fmt.Errorf("%w: the model %q is not pinned", ports.ErrTranscriberUnavailable, t.size())
	}
	pending, ok := t.pendingRuntime()
	if !ok {
		return nil, fmt.Errorf("%w: no runtime for %s", ports.ErrTranscriberUnavailable, t.target)
	}
	if t.models.Present(spec) {
		return nil, nil
	}
	return &ports.ModelMissingError{ModelSize: t.size(), Size: spec.Size + pending, Source: spec.URL}, nil
}

// pendingRuntime is the size of the runtime archives not installed yet;
// false when the runtime of this target is not pinned.
func (t *Transcriber) pendingRuntime() (int64, bool) {
	rel, ok := t.opts.Releases[t.target]
	if !ok || !rel.Whisper.pinned() || !rel.FFmpeg.pinned() {
		return 0, false
	}
	var size int64
	for _, a := range []struct {
		id    string
		asset Asset
	}{{"whisper-cli", rel.Whisper}, {"ffmpeg", rel.FFmpeg}} {
		dir := filepath.Join(t.opts.Root, a.id+"-"+a.asset.SHA256[:12])
		if installed(dir, t.exeName(a.id), a.asset.SHA256) == "" {
			size += a.asset.Size
		}
	}
	return size, true
}

// modelPath is the file of the speech model whisper-cli loads.
func (t *Transcriber) modelPath() (string, error) {
	if t.opts.Local != nil {
		return t.opts.Local.Model, nil
	}
	spec, err := t.modelSpec()
	if err != nil {
		return "", err
	}
	return t.models.Path(spec), nil
}

// Download fetches what transcribing needs, the user having accepted it:
// the runtime archives not installed yet, then the speech model of the
// configured size. Its progress counts the bytes of all of them, as Missing
// adds them up.
func (t *Transcriber) Download(ctx context.Context, progress func(percent int)) error {
	if t.opts.Local != nil {
		return nil
	}
	spec, err := t.modelSpec()
	if err != nil {
		return err
	}
	if !modelPinned(spec) {
		return fmt.Errorf("%w: the model %q is not pinned", ports.ErrTranscriberUnavailable, t.size())
	}
	pending, _ := t.pendingRuntime()
	bytes := newByteProgress(pending+spec.Size, monotonic(progress))
	bytes.report(0)
	if _, _, err := t.runtime(ctx, bytes.of); err != nil {
		return err
	}
	_, err = t.models.Ensure(ctx, spec, func(p embedmodel.Progress) { bytes.of("model", p.Done) })
	if err != nil {
		return downloadError(err)
	}
	bytes.report(100)
	return nil
}

// byteProgress turns the bytes done of several files into one percent.
type byteProgress struct {
	mu     sync.Mutex
	total  int64
	done   map[string]int64
	report func(int)
}

func newByteProgress(total int64, report func(int)) *byteProgress {
	return &byteProgress{total: max(total, 1), done: map[string]int64{}, report: report}
}

// of records the bytes done of one file.
func (b *byteProgress) of(file string, done int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.done[file] = done
	var sum int64
	for _, n := range b.done {
		sum += n
	}
	b.report(int(min(sum, b.total) * 100 / b.total))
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
// onBytes, if not nil, is told the bytes of the archive downloaded so far.
func (t *Transcriber) ensure(ctx context.Context, id, program string, a Asset, onBytes func(file string, done int64)) (string, error) {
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
	var report func(embedmodel.Progress)
	if onBytes != nil {
		report = func(p embedmodel.Progress) { onBytes(id, p.Done) }
	}
	archive, err := t.runtimes.Ensure(ctx, archiveSpec(id, a), report)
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
	_, _, err := t.runtime(ctx, nil)
	return err
}

func (t *Transcriber) runtime(ctx context.Context, onBytes func(file string, done int64)) (whisper, ffmpeg string, err error) {
	if l := t.opts.Local; l != nil {
		return l.Whisper, l.FFmpeg, nil
	}
	rel, ok := t.opts.Releases[t.target]
	if !ok {
		return "", "", fmt.Errorf("%w: no runtime for %s", ports.ErrTranscriberUnavailable, t.target)
	}
	if whisper, err = t.ensure(ctx, "whisper-cli", "whisper-cli", rel.Whisper, onBytes); err != nil {
		return "", "", err
	}
	if ffmpeg, err = t.ensure(ctx, "ffmpeg", "ffmpeg", rel.FFmpeg, onBytes); err != nil {
		return "", "", err
	}
	return whisper, ffmpeg, nil
}

// Transcribe writes the bytes to a temporary file, decodes it to 16 kHz
// mono WAV (at most MaxDuration and a second), refuses an audio longer than
// MaxDuration (ports.ErrAudioTooLong) before whisper runs, then runs one
// whisper-cli process on it, and returns the segments. It never downloads
// the model.
func (t *Transcriber) Transcribe(ctx context.Context, req ports.TranscribeRequest, progress func(percent int)) (ports.Transcript, error) {
	lang, err := t.language(req)
	if err != nil {
		return ports.Transcript{}, err
	}
	if err := checkAudio(req.Data); err != nil {
		return ports.Transcript{}, err
	}
	model, err := t.modelPath()
	if err != nil {
		return ports.Transcript{}, err
	}
	miss, err := t.Missing()
	switch {
	case err != nil:
		return ports.Transcript{}, err
	case miss != nil:
		return ports.Transcript{}, miss
	}
	whisper, ffmpeg, err := t.runtime(ctx, nil)
	if err != nil {
		return ports.Transcript{}, err
	}
	work, err := os.MkdirTemp("", "kleia-transcribe-")
	if err != nil {
		return ports.Transcript{}, fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	in := filepath.Join(work, "input")
	if err := os.WriteFile(in, req.Data, 0o600); err != nil {
		return ports.Transcript{}, fmt.Errorf("%w: %w", ports.ErrTranscriberUnavailable, err)
	}
	report := monotonic(progress)
	report(0)
	wav := filepath.Join(work, "audio.wav")
	duration, err := t.decode(ctx, ffmpeg, in, wav, req.MaxDuration)
	if err != nil {
		return ports.Transcript{}, err
	}
	out := filepath.Join(work, "transcript")
	args := []string{"-m", model, "-f", wav, "-l", lang, "-oj", "-of", out, "--print-progress"}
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

// decode runs ffmpeg on in, capped a second past limit (zero: no cap), and
// returns the duration of the WAV it wrote; one over limit is
// ports.ErrAudioTooLong.
func (t *Transcriber) decode(ctx context.Context, ffmpeg, in, wav string, limit time.Duration) (time.Duration, error) {
	if err := t.run(ctx, ffmpeg, decodeArgs(in, wav, limit), nil); err != nil {
		return 0, decodeError(err)
	}
	rate, channels, duration, err := wavInfo(wav)
	if err != nil || rate != 16000 || channels != 1 {
		return 0, fmt.Errorf("%w: %w", ports.ErrAudioUnreadable, errors.Join(err, errBadWAV))
	}
	if limit > 0 && duration > limit {
		return 0, fmt.Errorf("%w: more than %s", ports.ErrAudioTooLong, limit)
	}
	return duration, nil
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

// checkAudio refuses bytes that are not audio or video, by their content
// and never a name.
func checkAudio(data []byte) error {
	_, kind, ok := attachment.Detect(data[:min(len(data), sniffSize)])
	if !ok || (kind != ports.AttachmentAudio && kind != ports.AttachmentVideo) {
		return fmt.Errorf("%w: not an audio or video file", ports.ErrAudioUnreadable)
	}
	return nil
}

// decodeArgs is the ffmpeg command line: the first audio track (a video
// without one fails), 16 kHz mono 16-bit PCM in a WAV file, at most limit
// and a second (zero: all of it), so that a file over the limit is told
// without decoding all of it. Only the file protocol is allowed.
func decodeArgs(in, wav string, limit time.Duration) []string {
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", "file:" + in,
		"-vn", "-map", "0:a:0", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le",
	}
	if limit > 0 {
		args = append(args, "-t", strconv.FormatFloat((limit+time.Second).Seconds(), 'f', -1, 64))
	}
	return append(args, "-f", "wav", wav)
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
