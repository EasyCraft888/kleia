package whispercpp

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

type entry struct {
	name, content, link string
}

func tarGz(t *testing.T, entries ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0o755, Size: int64(len(e.content)), Typeflag: tar.TypeReg}
		if e.link != "" {
			hdr.Typeflag, hdr.Linkname, hdr.Size = tar.TypeSymlink, e.link, 0
		}
		if strings.HasSuffix(e.name, "/") {
			hdr.Typeflag, hdr.Mode, hdr.Size = tar.TypeDir, 0o755, 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(e.content))
	}
	_ = tw.Close()
	_ = gz.Close()
	p := filepath.Join(t.TempDir(), "a.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func zipFile(t *testing.T, entries ...entry) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, _ := zw.Create(e.name)
		_, _ = w.Write([]byte(e.content))
	}
	_ = zw.Close()
	p := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInstallFlattensAndVerifies(t *testing.T) {
	for name, archive := range map[string]string{
		"tar.gz": tarGz(t, entry{name: "top/whisper-cli", content: "exe"}, entry{name: "top/", content: ""}, entry{name: "libx.1.dylib", content: "lib"}),
		"zip":    zipFile(t, entry{name: "pkg/whisper-cli", content: "exe"}, entry{name: "pkg/", content: ""}, entry{name: "libx.dll", content: "lib"}),
	} {
		dir := filepath.Join(t.TempDir(), "whisper-abc")
		exe, err := install(archive, dir, "whisper-cli", "abc")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := installed(dir, "whisper-cli", "abc"); got != exe {
			t.Errorf("%s: installed %q, want %q", name, got, exe)
		}
		if installed(dir, "whisper-cli", "other") != "" || installed(dir, "other", "abc") != "" {
			t.Errorf("%s: another pin or program matched", name)
		}
		if err := os.WriteFile(exe, []byte("tampered"), 0o700); err != nil {
			t.Fatal(err)
		}
		if installed(dir, "whisper-cli", "abc") != "" {
			t.Errorf("%s: a tampered file passed", name)
		}
	}
	if installed(t.TempDir(), "whisper-cli", "abc") != "" {
		t.Error("an empty folder passed")
	}
}

func TestInstallSymlinkAndRefusals(t *testing.T) {
	if runtime.GOOS != "windows" {
		dir := filepath.Join(t.TempDir(), "r")
		a := tarGz(t, entry{name: "whisper-cli", content: "exe"}, entry{name: "libx.1.so", link: "libx.so.1.0"}, entry{name: "libx.so.1.0", content: "lib"})
		exe, err := install(a, dir, "whisper-cli", "abc")
		if err != nil || installed(dir, "whisper-cli", "abc") != exe {
			t.Fatalf("%v", err)
		}
		if err := os.Remove(filepath.Join(dir, "libx.1.so")); err != nil {
			t.Fatal(err)
		}
		if installed(dir, "whisper-cli", "abc") != "" {
			t.Error("a missing link passed")
		}
	}
	for name, a := range map[string]string{
		"no executable": tarGz(t, entry{name: "LICENSE", content: "x"}),
		"repeated name": tarGz(t, entry{name: "whisper-cli", content: "a"}, entry{name: "x/whisper-cli", content: "b"}),
		"unsafe link":   tarGz(t, entry{name: "whisper-cli", content: "a"}, entry{name: "l", link: ".."}),
		"not an archive": func() string {
			p := filepath.Join(t.TempDir(), "x.tar.gz")
			_ = os.WriteFile(p, []byte("junk"), 0o600)
			return p
		}(),
		"not a zip": func() string {
			p := filepath.Join(t.TempDir(), "x.zip")
			_ = os.WriteFile(p, []byte("junk"), 0o600)
			return p
		}(),
		"missing": filepath.Join(t.TempDir(), "none.tar.gz"),
	} {
		root := t.TempDir()
		if _, err := install(a, filepath.Join(root, "r"), "whisper-cli", "abc"); err == nil {
			t.Errorf("%s: installed", name)
		}
		if _, err := os.Stat(filepath.Join(root, "r")); !os.IsNotExist(err) {
			t.Errorf("%s: left a runtime behind", name)
		}
		if left, _ := filepath.Glob(filepath.Join(root, "*")); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
}

func wav(rate, channels, dataLen int, extra ...[]byte) []byte {
	var b []byte
	b = append(b, "RIFF\x00\x00\x00\x00WAVE"...)
	b = append(b, "fmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, uint16(channels))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate))
	b = binary.LittleEndian.AppendUint32(b, uint32(rate*channels*2))
	b = binary.LittleEndian.AppendUint16(b, uint16(channels*2))
	b = binary.LittleEndian.AppendUint16(b, 16)
	for _, e := range extra {
		b = append(b, e...)
	}
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(dataLen))
	return append(b, make([]byte, dataLen)...)
}

func TestWavInfo(t *testing.T) {
	write := func(data []byte) string {
		p := filepath.Join(t.TempDir(), "a.wav")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rate, ch, d, err := wavInfo(write(wav(16000, 1, 32000*3)))
	if err != nil || rate != 16000 || ch != 1 || d != 3*time.Second {
		t.Errorf("%d %d %v %v", rate, ch, d, err)
	}
	// A chunk before the data, and a data size the decoder could not write.
	list := append([]byte("LIST\x03\x00\x00\x00abc"), 0)
	data := wav(16000, 1, 32000, list)
	binary.LittleEndian.PutUint32(data[len(data)-32000-4:], 0)
	if _, _, d, err := wavInfo(write(data)); err != nil || d != time.Second {
		t.Errorf("%v %v", d, err)
	}
	for name, bad := range map[string][]byte{
		"empty":       nil,
		"not riff":    []byte("RIFX0000WAVE and more bytes"),
		"no chunks":   []byte("RIFF0000WAVE"),
		"short fmt":   append([]byte("RIFF0000WAVEfmt \x04\x00\x00\x00"), 1, 2, 3, 4),
		"no format":   append([]byte("RIFF0000WAVEdata\x00\x00\x00\x00"), 0),
		"cut fmt":     append([]byte("RIFF0000WAVEfmt \x10\x00\x00\x00"), 1, 2, 3),
		"cut chunk":   append([]byte("RIFF0000WAVEJUNK\xff\xff\xff\x7f"), 1),
		"cut at skip": append([]byte("RIFF0000WAVEfmt \x14\x00\x00\x00"), make([]byte, 16)...),
	} {
		if _, _, _, err := wavInfo(write(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, _, err := wavInfo(filepath.Join(t.TempDir(), "none.wav")); err == nil {
		t.Error("a missing file")
	}
}

func TestParseOutputAndProgress(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.json")
	const doc = `{"result":{"language":"fr"},"transcription":[
	  {"offsets":{"from":0,"to":1500},"text":" Bonjour "},
	  {"offsets":{"from":1500,"to":1500},"text":"   "}]}`
	if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	lang, segs, err := parseOutput(p)
	if err != nil || lang != "fr" || len(segs) != 1 || segs[0].Text != "Bonjour" || segs[0].End != 1500*time.Millisecond {
		t.Errorf("%q %+v %v", lang, segs, err)
	}
	_ = os.WriteFile(p, []byte("{"), 0o600)
	if _, _, err := parseOutput(p); err == nil {
		t.Error("broken JSON accepted")
	}
	if _, _, err := parseOutput(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("missing file accepted")
	}
	for line, want := range map[string]int{
		"whisper_print_progress_callback: progress =  25%": 25,
		"progress = 100%": 100,
	} {
		if got, ok := progressOf(line); !ok || got != want {
			t.Errorf("%q: %d %v", line, got, ok)
		}
	}
	for _, line := range []string{"loading model", "progress = 250%", "progress = x%"} {
		if _, ok := progressOf(line); ok {
			t.Errorf("%q read as progress", line)
		}
	}
	var seen []int
	report := monotonic(func(p int) { seen = append(seen, p) })
	for _, v := range []int{0, 0, 10, 5, 10, 40, 100} {
		report(v)
	}
	if !slices.Equal(seen, []int{0, 10, 40, 100}) {
		t.Errorf("%v", seen)
	}
	monotonic(nil)(5) // no callback: nothing happens
}

func TestOptionsAndNames(t *testing.T) {
	tr := New(Options{Root: t.TempDir(), ModelsDir: t.TempDir()})
	if tr.size() != "small" {
		t.Errorf("size %q", tr.size())
	}
	if lang, err := tr.language(ports.TranscribeRequest{}); lang != "auto" || err != nil {
		t.Errorf("%q %v", lang, err)
	}
	if lang, _ := tr.language(ports.TranscribeRequest{Language: " Auto "}); lang != "auto" {
		t.Errorf("%q", lang)
	}
	tr.target = "windows_arm64"
	if tr.exeName("ffmpeg") != "ffmpeg.exe" {
		t.Error("no .exe on Windows")
	}
	if !strings.HasSuffix(archiveSpec("x", Asset{URL: "https://h/a.zip", SHA256: strings.Repeat("a", 64)}).File, ".zip") {
		t.Error("a zip is not kept as a zip")
	}
}

func TestRunErrors(t *testing.T) {
	tr := New(Options{Root: t.TempDir(), ModelsDir: t.TempDir()})
	err := tr.run(context.Background(), filepath.Join(t.TempDir(), "none"), nil, nil)
	if err == nil || errors.Is(err, errExit) {
		t.Errorf("%v", err)
	}
	if got := decodeError(err); !errors.Is(got, ports.ErrTranscriberUnavailable) {
		t.Errorf("%v", got)
	}
	if got := decodeError(context.Canceled); !errors.Is(got, context.Canceled) {
		t.Errorf("%v", got)
	}
}

func TestLineWriterKeepsTheEndOfTheOutput(t *testing.T) {
	var lines []string
	w := &lineWriter{on: func(l string) { lines = append(lines, l) }}
	_, _ = w.Write([]byte("one\r\ntw"))
	_, _ = w.Write([]byte("o\n\n" + strings.Repeat("x", 3*tailSize) + "\n"))
	if len(lines) != 3 || lines[0] != "one" || lines[1] != "two" {
		t.Errorf("%d lines", len(lines))
	}
	if len(w.String()) != tailSize-1 {
		t.Errorf("tail of %d bytes", len(w.String()))
	}
}

func TestNonSpeechTokens(t *testing.T) {
	for _, text := range []string{"[BLANK_AUDIO]", "[MUSIC]", "[Music]", "[ Silence ]", "(silence)", "(music playing)", "[SOUND]"} {
		if !nonSpeech(text) {
			t.Errorf("%q kept as speech", text)
		}
	}
	for _, text := range []string{
		"Hello", "[BLANK_AUDIO] Hello", "Hello (again)", "[1]", "(see page 4)", "[Hello, world]",
		"[a very long annotation that is surely speech]", "[]", "()",
	} {
		if nonSpeech(text) {
			t.Errorf("%q dropped as not speech", text)
		}
	}
	p := filepath.Join(t.TempDir(), "t.json")
	const doc = `{"result":{"language":"en"},"transcription":[
	  {"offsets":{"from":0,"to":1500},"text":" Hello "},
	  {"offsets":{"from":1500,"to":3000},"text":" [BLANK_AUDIO]"},
	  {"offsets":{"from":3000,"to":4000},"text":" (silence) "}]}`
	if err := os.WriteFile(p, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, segs, err := parseOutput(p); err != nil || len(segs) != 1 || segs[0].Text != "Hello" {
		t.Errorf("%+v %v", segs, err)
	}
}
