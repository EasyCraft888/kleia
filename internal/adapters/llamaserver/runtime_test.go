package llamaserver_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
	"github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest"
)

// packFake packs the fake server as the build does and returns the payload.
func packFake(t *testing.T) (payloadDir, llamaserver.Manifest) {
	t.Helper()
	exe, err := llamaservertest.Build()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := llamaservertest.OfficialArchive(exe)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	m, err := llamaserver.Pack(archive, llamaserver.TarGz, "test_target", out)
	if err != nil {
		t.Fatal(err)
	}
	return payloadDir(out), m
}

// serverName is the name of the fake server in its archive.
func serverName() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

// payloadDir is a payload on disk.
type payloadDir string

func (d payloadDir) Open(name string) (fs.File, error) { return os.DirFS(string(d)).Open(name) }

func names(m llamaserver.Manifest) []string {
	var out []string
	for _, f := range m.Files {
		out = append(out, f.Name)
	}
	return out
}

func TestPackKeepsTheServerAndItsLibraries(t *testing.T) {
	_, m := packFake(t)
	want := []string{"LICENSE", "libggml.1.0.0.dylib", "libggml.1.dylib", "libllama-server-impl.dylib", serverName()}
	if !slices.Equal(names(m), want) {
		t.Fatalf("files %v, want %v", names(m), want)
	}
	if m.Build != llamaserver.Build || m.Target != "test_target" || m.Executable != serverName() {
		t.Errorf("manifest %+v", m)
	}
	for _, f := range m.Files {
		if (f.Link == "") == (f.SHA256 == "") {
			t.Errorf("%s: link %q, sha %q", f.Name, f.Link, f.SHA256)
		}
	}
}

func TestPackZip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"llama-server.exe": "exe", "ggml-cpu-haswell.dll": "dll", "llama-cli-impl.dll": "no",
		"llama-server-impl.dll": "yes", "llama-cli.exe": "no",
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(content))
	}
	_, _ = zw.Create("folder/")
	_ = zw.Close()
	m, err := llamaserver.Pack(buf.Bytes(), llamaserver.FormatOf("x.zip"), "windows_amd64", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ggml-cpu-haswell.dll", "llama-server-impl.dll", "llama-server.exe"}; !slices.Equal(names(m), want) {
		t.Fatalf("files %v", names(m))
	}
	if m.Executable != "llama-server.exe" {
		t.Errorf("executable %q", m.Executable)
	}
}

func TestPackRefusesAnArchiveWithoutServer(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("llama-cli")
	_, _ = w.Write([]byte("x"))
	_ = zw.Close()
	if _, err := llamaserver.Pack(buf.Bytes(), llamaserver.Zip, "t", t.TempDir()); err == nil {
		t.Fatal("an archive without llama-server was packed")
	}
	if _, err := llamaserver.Pack([]byte("not an archive"), llamaserver.TarGz, "t", t.TempDir()); err == nil {
		t.Fatal("garbage was packed")
	}
	if _, err := llamaserver.Pack([]byte("not an archive"), llamaserver.Zip, "t", t.TempDir()); err == nil {
		t.Fatal("garbage was packed")
	}
	if llamaserver.FormatOf("a.tar.gz") != llamaserver.TarGz {
		t.Error("tar.gz format")
	}
}

func TestInstallExtractsVerifiesAndRepairs(t *testing.T) {
	payload, m := packFake(t)
	root := t.TempDir()
	exe, err := llamaserver.Install(payload, root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, llamaserver.Build)
	if exe != filepath.Join(dir, serverName()) {
		t.Fatalf("executable %s", exe)
	}
	if err := llamaserver.Verify(dir, m); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if link, err := os.Readlink(filepath.Join(dir, "libggml.1.dylib")); err != nil || link != "libggml.1.0.0.dylib" {
			t.Errorf("link %q, %v", link, err)
		}
	}

	// A tampered file is detected, then extracted again.
	if err := os.WriteFile(exe, []byte("tampered"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := llamaserver.Verify(dir, m); !errors.Is(err, llamaserver.ErrRuntimeCorrupted) {
		t.Fatalf("tampered runtime: %v", err)
	}
	if _, err := llamaserver.Install(payload, root); err != nil {
		t.Fatal(err)
	}
	if err := llamaserver.Verify(dir, m); err != nil {
		t.Fatalf("not repaired: %v", err)
	}
	// A broken link is detected too.
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "libggml.1.dylib")
		_ = os.Remove(link)
		_ = os.Symlink("elsewhere", link)
		if err := llamaserver.Verify(dir, m); !errors.Is(err, llamaserver.ErrRuntimeCorrupted) {
			t.Fatalf("broken link: %v", err)
		}
	}
	// No temporary folder is left behind.
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Errorf("left in the runtime folder: %v", entries)
	}
}

func TestInstallWithoutPayload(t *testing.T) {
	if _, err := llamaserver.Install(fstest.MapFS{}, t.TempDir()); !errors.Is(err, llamaserver.ErrRuntimeMissing) {
		t.Fatalf("empty payload: %v", err)
	}
	bad := fstest.MapFS{llamaserver.ManifestName: {Data: []byte("{")}}
	if _, err := llamaserver.Install(bad, t.TempDir()); err == nil {
		t.Fatal("unreadable manifest accepted")
	}
	empty := fstest.MapFS{llamaserver.ManifestName: {Data: []byte(`{"build":"b1"}`)}}
	if _, err := llamaserver.Install(empty, t.TempDir()); !errors.Is(err, llamaserver.ErrRuntimeMissing) {
		t.Fatalf("incomplete manifest: %v", err)
	}
	// The real payload of this test build is empty (nothing fetched).
	if _, err := llamaserver.ReadManifest(llamaserver.Payload()); err != nil && !errors.Is(err, llamaserver.ErrRuntimeMissing) {
		t.Fatalf("payload of the build: %v", err)
	}
}

func TestInstallRefusesUnsafeNames(t *testing.T) {
	for _, name := range []string{"../evil", "a/b", `a\b`, ".."} {
		m := fstest.MapFS{llamaserver.ManifestName: {Data: []byte(`{"build":"b1","executable":"x","files":[{"name":"` +
			jsonEscape(name) + `","sha256":"00"}]}`)}}
		if _, err := llamaserver.Install(m, t.TempDir()); !errors.Is(err, llamaserver.ErrRuntimeCorrupted) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestInstallRefusesAnArchiveThatDoesNotMatch(t *testing.T) {
	payload, _ := packFake(t)
	manifest, _ := os.ReadFile(filepath.Join(string(payload), llamaserver.ManifestName))
	archive, _ := os.ReadFile(filepath.Join(string(payload), llamaserver.ArchiveName))
	// A manifest that does not list a file of the archive.
	short := bytes.Replace(manifest, []byte(`"name": "LICENSE"`), []byte(`"name": "OTHER"`), 1)
	fs := fstest.MapFS{llamaserver.ManifestName: {Data: short}, llamaserver.ArchiveName: {Data: archive}}
	if _, err := llamaserver.Install(fs, t.TempDir()); !errors.Is(err, llamaserver.ErrRuntimeCorrupted) {
		t.Fatalf("unlisted file: %v", err)
	}
	// An archive that is not one.
	fs = fstest.MapFS{llamaserver.ManifestName: {Data: manifest}, llamaserver.ArchiveName: {Data: []byte("garbage")}}
	if _, err := llamaserver.Install(fs, t.TempDir()); err == nil {
		t.Fatal("garbage archive installed")
	}
	// A missing archive.
	fs = fstest.MapFS{llamaserver.ManifestName: {Data: manifest}}
	if _, err := llamaserver.Install(fs, t.TempDir()); err == nil {
		t.Fatal("missing archive installed")
	}
	// A checksum that does not match.
	wrong := bytes.Replace(manifest, []byte(`"sha256": "`), []byte(`"sha256": "0`), 1)
	fs = fstest.MapFS{llamaserver.ManifestName: {Data: wrong}, llamaserver.ArchiveName: {Data: archive}}
	if _, err := llamaserver.Install(fs, t.TempDir()); !errors.Is(err, llamaserver.ErrRuntimeCorrupted) {
		t.Fatalf("wrong checksum: %v", err)
	}
}

func jsonEscape(s string) string {
	return string(bytes.ReplaceAll([]byte(s), []byte(`\`), []byte(`\\`)))
}
