package whispercpp_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/embedmodel"
	"github.com/easycraft/kleia/internal/adapters/whispercpp"
	"github.com/easycraft/kleia/internal/adapters/whispercpp/whispercpptest"
	"github.com/easycraft/kleia/internal/ports"
)

var target = runtime.GOOS + "_" + runtime.GOARCH

// rig is a transcriber over fake programs served by a local server.
type rig struct {
	t        *testing.T
	root     string
	models   string
	record   string
	server   *httptest.Server
	mu       sync.Mutex
	requests []string
	settings ports.TranscriptionSettings
	opts     whispercpp.Options
	releases map[string]whispercpp.Release
	specs    map[string]embedmodel.Spec
	whisper  []byte // archives, by what the server serves
	ffmpeg   []byte
	model    []byte
}

func newRig(t *testing.T, env ...string) *rig {
	t.Helper()
	exe, err := whispercpptest.Build()
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, root: t.TempDir(), models: t.TempDir(), record: t.TempDir()}
	if r.whisper, err = whispercpptest.Archive(exe, "whisper-cli", false); err != nil {
		t.Fatal(err)
	}
	if r.ffmpeg, err = whispercpptest.Archive(exe, "ffmpeg", false); err != nil {
		t.Fatal(err)
	}
	r.model = []byte(strings.Repeat("model ", 100))
	r.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.requests = append(r.requests, req.URL.Path)
		r.mu.Unlock()
		switch req.URL.Path {
		case "/whisper.tar.gz":
			_, _ = w.Write(r.whisper)
		case "/ffmpeg.tar.gz":
			_, _ = w.Write(r.ffmpeg)
		case "/ggml-small.bin":
			_, _ = w.Write(r.model)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(r.server.Close)
	r.releases = map[string]whispercpp.Release{target: {
		Whisper: whispercpp.Asset{URL: r.server.URL + "/whisper.tar.gz", SHA256: whispercpptest.Sum(r.whisper), Size: int64(len(r.whisper))},
		FFmpeg:  whispercpp.Asset{URL: r.server.URL + "/ffmpeg.tar.gz", SHA256: whispercpptest.Sum(r.ffmpeg), Size: int64(len(r.ffmpeg))},
	}}
	r.specs = map[string]embedmodel.Spec{
		"small": {ID: "whisper-small", URL: r.server.URL + "/ggml-small.bin", SHA256: whispercpptest.Sum(r.model), Size: int64(len(r.model)), File: "ggml-small.bin"},
	}
	r.settings = ports.TranscriptionSettings{ModelSize: "small"}
	r.opts = whispercpp.Options{
		Root: r.root, ModelsDir: r.models, Target: target,
		Settings: func() ports.TranscriptionSettings { return r.settings },
		Env:      append([]string{"FAKE_RECORD_DIR=" + r.record}, env...),
	}
	return r
}

// transcriber builds it from the current state of the rig.
func (r *rig) transcriber() *whispercpp.Transcriber {
	r.opts.Releases, r.opts.ModelSpecs = r.releases, r.specs
	return whispercpp.New(r.opts)
}

// installModel puts the model in place, as a past download would have.
func (r *rig) installModel() {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.models, "ggml-small.bin"), r.model, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) requested() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.requests...)
}

// audio is the bytes of a file whose content is an MP3 (an ID3 tag), named
// for the reader of the test only.
func (r *rig) audio(string) []byte {
	return []byte("ID3\x04\x00\x00\x00\x00\x00\x00audio")
}

// video is the bytes of an MP4 video.
func (r *rig) video() []byte {
	return []byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41")
}

func alive(pid int) bool {
	if pid == 0 {
		return false
	}
	return processAlive(pid)
}

func skipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("covered by the job object tests of procsup")
	}
}

func runtimeIsWindows() bool { return runtime.GOOS == "windows" }
