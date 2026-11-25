package whispercpp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/adapters/whispercpp/whispercpptest"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscribeDownloadsTheRuntimeOnFirstUseOnly(t *testing.T) {
	r := newRig(t)
	r.installModel()
	tr := r.transcriber()
	var seen []int
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("memo.mp3")}, func(p int) { seen = append(seen, p) })
	if err != nil {
		t.Fatal(err)
	}
	if got.Language != "en" || got.Decoder != whispercpp.Decoder || got.Duration != 6*time.Second || len(got.Segments) != 2 {
		t.Fatalf("%+v", got)
	}
	if s := got.Segments[1]; s.Start != 2500*time.Millisecond || s.End != 6*time.Second || s.Text != "Let us begin" {
		t.Errorf("segment %+v", s)
	}
	if !slices.IsSorted(seen) || seen[0] != 0 || seen[len(seen)-1] != 100 {
		t.Errorf("progress %v", seen)
	}
	if got := r.requested(); len(got) != 2 {
		t.Errorf("requests %v: want the two archives", got)
	}
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("again.mp3")}, nil); err != nil {
		t.Fatal(err)
	}
	if got := r.requested(); len(got) != 2 {
		t.Errorf("a second use downloaded again: %v", got)
	}
	// A new transcriber over the same folder finds the runtime in place.
	if _, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("x.mp3")}, nil); err != nil || len(r.requested()) != 2 {
		t.Fatalf("%v %v", err, r.requested())
	}
}

func TestTheDecoderGetsMonoSixteenKilohertzAndIsCleanedUp(t *testing.T) {
	r := newRig(t)
	r.installModel()
	if _, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.video()}, nil); err != nil {
		t.Fatal(err)
	}
	dec, _ := whispercpptest.Calls(r.record, "ffmpeg")
	wh, _ := whispercpptest.Calls(r.record, "whisper-cli")
	if len(dec) != 1 || filepath.Dir(dec[0].Input) != filepath.Dir(dec[0].Output) || dec[0].Rate != 16000 || dec[0].Channels != 1 {
		t.Fatalf("decoder %+v", dec)
	}
	// Only the sound of the video: no video stream, the first audio track.
	if args := strings.Join(dec[0].Args, " "); !strings.Contains(args, "-vn -map 0:a:0") || strings.Contains(args, "-t ") {
		t.Errorf("decoder arguments %s", args)
	}
	if _, err := os.Stat(dec[0].Input); !os.IsNotExist(err) {
		t.Errorf("the temporary copy of the file is still there: %v", err)
	}
	if len(wh) != 1 || wh[0].Rate != 16000 || wh[0].Channels != 1 || wh[0].Model != "ggml-small.bin" || wh[0].Language != "auto" {
		t.Fatalf("whisper %+v", wh)
	}
	if _, err := os.Stat(dec[0].Output); !os.IsNotExist(err) {
		t.Errorf("the temporary WAV is still there: %v", err)
	}
}

func TestLanguageOfTheRequestThenOfTheSettings(t *testing.T) {
	r := newRig(t)
	r.installModel()
	tr := r.transcriber()
	ctx := context.Background()
	r.settings.Language = "fr"
	if got, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil); err != nil || got.Language != "fr" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: r.audio("b.mp3"), Language: "DE"}, nil); err != nil || got.Language != "de" {
		t.Fatalf("%+v %v", got, err)
	}
	wh, _ := whispercpptest.Calls(r.record, "whisper-cli")
	if len(wh) != 2 || wh[0].Language != "fr" || wh[1].Language != "de" {
		t.Errorf("%+v", wh)
	}
	_, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: r.audio("c.mp3"), Language: "xx"}, nil)
	if !errors.Is(err, ports.ErrLanguageUnsupported) {
		t.Errorf("xx: %v", err)
	}
	if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 2 {
		t.Error("whisper ran for an unsupported language")
	}
}

func TestMissingModelIsTypedAndNothingIsDownloaded(t *testing.T) {
	r := newRig(t)
	tr := r.transcriber()
	_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil)
	var miss *ports.ModelMissingError
	// The size of all that is still to download: the model and the runtime.
	total := int64(len(r.model) + len(r.whisper) + len(r.ffmpeg))
	if !errors.As(err, &miss) || miss.ModelSize != "small" || miss.Size != total || miss.Source != r.specs["small"].URL {
		t.Fatalf("%v", err)
	}
	if got := r.requested(); len(got) != 0 {
		t.Errorf("downloaded %v", got)
	}
	if got, err := tr.Missing(); err != nil || got == nil || got.Size != miss.Size {
		t.Errorf("Missing %v, %v", got, err)
	}
	// Once the runtime is in place, the model alone is left.
	if err := tr.EnsureRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, err := tr.Missing(); err != nil || got == nil || got.Size != int64(len(r.model)) {
		t.Errorf("Missing %+v, %v once the runtime is installed", got, err)
	}
	// Without a runtime for the target, the model is not offered: the
	// transcription is unavailable.
	r.releases = nil
	if got, err := r.transcriber().Missing(); got != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("Missing %+v, %v without a runtime", got, err)
	}
}

func TestDownloadReportsProgressThenTranscribingWorks(t *testing.T) {
	r := newRig(t)
	tr := r.transcriber()
	var seen []int
	if err := tr.Download(context.Background(), func(p int) { seen = append(seen, p) }); err != nil {
		t.Fatal(err)
	}
	if !slices.IsSorted(seen) || seen[len(seen)-1] != 100 {
		t.Errorf("progress %v", seen)
	}
	// The runtime archives, far larger than the model of the tests, move
	// the bar before the model does.
	if !slices.ContainsFunc(seen, func(p int) bool { return p > 0 && p < 100 }) {
		t.Errorf("progress %v: nothing between 0 and 100 while the runtime downloads", seen)
	}
	if got, err := tr.Missing(); got != nil || err != nil {
		t.Errorf("the model is still missing: %+v, %v", got, err)
	}
	data, err := os.ReadFile(filepath.Join(r.models, "ggml-small.bin"))
	if err != nil || whispercpptest.Sum(data) != r.specs["small"].SHA256 {
		t.Errorf("the model on disk: %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadFailures(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.transcriber().Download(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	r.model = []byte("another model") // the server no longer serves what is pinned
	if err := r.transcriber().Download(context.Background(), nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("mismatch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.models, "ggml-small.bin")); !os.IsNotExist(err) {
		t.Errorf("a model that does not match its pin was kept: %v", err)
	}
	r.specs["small"] = whispercpp.Models["small"] // not pinned yet
	if err := r.transcriber().Download(context.Background(), nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("unpinned: %v", err)
	}
	if got, err := r.transcriber().Missing(); got != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("an unpinned model: %+v, %v", got, err)
	}
	r.settings.ModelSize = "medium"
	if err := r.transcriber().Download(context.Background(), nil); !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("unknown size: %v", err)
	}
	if got, err := r.transcriber().Missing(); got != nil || !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Errorf("an unknown size: %+v, %v", got, err)
	}
}

func TestUnpinnedRuntimeIsUnavailable(t *testing.T) {
	for name, edit := range map[string]func(*rig){
		"empty whisper pin": func(r *rig) { rel := r.releases[target]; rel.Whisper.SHA256 = ""; r.releases[target] = rel },
		"empty ffmpeg pin":  func(r *rig) { rel := r.releases[target]; rel.FFmpeg.URL = ""; r.releases[target] = rel },
		"no size":           func(r *rig) { rel := r.releases[target]; rel.FFmpeg.Size = 0; r.releases[target] = rel },
		"no target":         func(r *rig) { r.releases = nil },
		"the shipped pins":  func(r *rig) { r.releases = whispercpp.Releases; r.opts.Target = "darwin_arm64" },
		"unpinned model":    func(r *rig) { r.specs["small"] = whispercpp.Models["small"] },
		"unknown model":     func(r *rig) { r.settings.ModelSize = "huge" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.installModel()
			edit(r)
			tr := r.transcriber()
			_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil)
			if !errors.Is(err, ports.ErrTranscriberUnavailable) {
				t.Fatalf("%v", err)
			}
			if err := tr.EnsureRuntime(context.Background()); !errors.Is(err, ports.ErrTranscriberUnavailable) && name != "unpinned model" && name != "unknown model" {
				t.Errorf("EnsureRuntime: %v", err)
			}
			if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 0 {
				t.Error("a process was started")
			}
		})
	}
}

func TestTheShippedPinsAreEmptyUntilPinned(t *testing.T) {
	// Until tools/pinwhisper has run, no target is usable.
	for target, rel := range whispercpp.Releases {
		if rel.Whisper.URL == "" || rel.FFmpeg.URL == "" {
			t.Errorf("%s: the URL is part of the generated file", target)
		}
	}
	for _, size := range ports.TranscriptionModelSizes() {
		if _, ok := whispercpp.Models[size]; !ok {
			t.Errorf("no model for the size %q", size)
		}
	}
}

func TestRuntimeThatDoesNotMatchItsPinIsRefused(t *testing.T) {
	r := newRig(t)
	r.installModel()
	if err := r.transcriber().EnsureRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The pin changes (a new release): what is installed is not what is
	// pinned, and what the server serves does not match the new pin either.
	rel := r.releases[target]
	rel.Whisper.SHA256 = strings.Repeat("ab", 32)
	r.releases[target] = rel
	_, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil)
	if !errors.Is(err, ports.ErrTranscriberUnavailable) {
		t.Fatalf("%v", err)
	}
	if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 0 {
		t.Error("a runtime that does not match its pin was started")
	}
}

func TestTamperedRuntimeIsInstalledAgainFromTheVerifiedArchive(t *testing.T) {
	r := newRig(t)
	r.installModel()
	tr := r.transcriber()
	if err := tr.EnsureRuntime(context.Background()); err != nil {
		t.Fatal(err)
	}
	dirs, _ := filepath.Glob(filepath.Join(r.root, "whisper-cli-*"))
	if len(dirs) != 1 {
		t.Fatalf("%v", dirs)
	}
	exe := filepath.Join(dirs[0], "whisper-cli")
	if runtimeIsWindows() {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, []byte("tampered"), 0o700); err != nil {
		t.Fatal(err)
	}
	before := len(r.requested())
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(exe); string(data) == "tampered" {
		t.Error("the tampered file was started")
	}
	if len(r.requested()) != before {
		t.Error("the verified archive was downloaded again")
	}
}

func TestUnreadableFiles(t *testing.T) {
	r := newRig(t)
	r.installModel()
	tr := r.transcriber()
	for name, data := range map[string][]byte{
		"text":  []byte("this is only text"),
		"empty": nil,
	} {
		_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: data}, nil)
		if !errors.Is(err, ports.ErrAudioUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, _ := whispercpptest.Calls(r.record, "ffmpeg"); len(got) != 0 {
		t.Error("the decoder ran on a file that is not audio")
	}
}

func TestTheDecoderRefusingTheFileMeansUnreadable(t *testing.T) {
	r := newRig(t, "FAKE_FFMPEG_FAIL=1")
	r.installModel()
	_, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil)
	if !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Fatalf("%v", err)
	}
	if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 0 {
		t.Error("whisper ran without audio")
	}
}

func TestWhisperFailingMeansUnavailable(t *testing.T) {
	r := newRig(t, "FAKE_WHISPER_FAIL=1")
	r.installModel()
	_, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("a.mp3")}, nil)
	if !errors.Is(err, ports.ErrTranscriberUnavailable) || !strings.Contains(err.Error(), "failed to process audio") {
		t.Fatalf("%v", err)
	}
}

func TestCancelKillsTheRunningProcess(t *testing.T) {
	skipWindows(t)
	for program, env := range map[string]string{"whisper-cli": "FAKE_WHISPER_SLOW=1", "ffmpeg": "FAKE_FFMPEG_SLOW=1"} {
		t.Run(program, func(t *testing.T) {
			r := newRig(t, env)
			r.installModel()
			tr := r.transcriber()
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() {
				_, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: r.audio("long.mp3")}, nil)
				done <- err
			}()
			var pid int
			waitFor(t, "the process starts", func() bool { pid = whispercpptest.Pid(r.record, program); return pid != 0 && alive(pid) })
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("%v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("still running")
			}
			if alive(pid) {
				t.Error("the process was left running")
			}
		})
	}
}

func TestProcessesRunUnderTheSupervisor(t *testing.T) {
	skipWindows(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, "FAKE_WHISPER_SLOW=1")
	r.opts.Supervisor = self
	r.installModel()
	tr := r.transcriber()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := tr.Transcribe(ctx, ports.TranscribeRequest{Data: r.audio("long.mp3")}, nil)
		done <- err
	}()
	var pid int
	waitFor(t, "whisper starts", func() bool { pid = whispercpptest.Pid(r.record, "whisper-cli"); return pid != 0 && alive(pid) })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
	waitFor(t, "whisper is gone", func() bool { return !alive(pid) })
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAVideoWithoutSoundIsUnreadable(t *testing.T) {
	r := newRig(t, "FAKE_FFMPEG_NOAUDIO=1")
	r.installModel()
	_, err := r.transcriber().Transcribe(context.Background(), ports.TranscribeRequest{Data: r.video()}, nil)
	if !errors.Is(err, ports.ErrAudioUnreadable) {
		t.Fatalf("%v", err)
	}
	if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 0 {
		t.Error("whisper ran without audio")
	}
}

func TestTheDecodeIsCappedAndALongerAudioIsRefusedBeforeWhisper(t *testing.T) {
	r := newRig(t)
	r.installModel()
	tr := r.transcriber()
	// The fake decoder writes six seconds, cut to -t: 3 s + 1 s is over 3 s.
	_, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("long.mp3"), MaxDuration: 3 * time.Second}, nil)
	if !errors.Is(err, ports.ErrAudioTooLong) {
		t.Fatalf("%v", err)
	}
	dec, _ := whispercpptest.Calls(r.record, "ffmpeg")
	if len(dec) != 1 || !strings.Contains(strings.Join(dec[0].Args, " "), "-t 4 ") {
		t.Errorf("decoder %+v", dec)
	}
	if got, _ := whispercpptest.Calls(r.record, "whisper-cli"); len(got) != 0 {
		t.Error("whisper ran on an audio over the limit")
	}
	// Within the limit, it is transcribed.
	got, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("short.mp3"), MaxDuration: time.Minute}, nil)
	if err != nil || got.Duration != 6*time.Second {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestALocalRuntimeIsUsedAsItIs(t *testing.T) {
	r := newRig(t)
	exe, err := whispercpptest.Build()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	suffix := ""
	if runtimeIsWindows() {
		suffix = ".exe"
	}
	local := &whispercpp.Local{
		Whisper: filepath.Join(bin, "whisper-cli"+suffix),
		FFmpeg:  filepath.Join(bin, "ffmpeg"+suffix),
		Model:   filepath.Join(bin, "ggml-medium.bin"),
	}
	if err := os.WriteFile(local.Model, r.model, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{local.Whisper, local.FFmpeg} {
		if err := os.WriteFile(p, data, 0o700); err != nil { //nolint:gosec // an executable of the test
			t.Fatal(err)
		}
	}
	// Nothing is pinned and the size of the settings is unknown: neither
	// matters with a local runtime.
	r.releases, r.specs = map[string]whispercpp.Release{}, nil
	r.settings.ModelSize = "large"
	r.opts.Local = local
	tr := r.transcriber()
	if miss, err := tr.Missing(); miss != nil || err != nil {
		t.Fatalf("missing %v %v", miss, err)
	}
	if err := tr.Download(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Transcribe(context.Background(), ports.TranscribeRequest{Data: r.audio("memo.mp3")}, nil); err != nil {
		t.Fatal(err)
	}
	wh, _ := whispercpptest.Calls(r.record, "whisper-cli")
	if len(wh) != 1 || !slices.Contains(wh[0].Args, local.Model) {
		t.Fatalf("whisper-cli calls %+v, want the local model", wh)
	}
	if got := r.requested(); len(got) != 0 {
		t.Errorf("downloaded %v", got)
	}
}
