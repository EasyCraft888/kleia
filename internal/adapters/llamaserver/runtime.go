// Package llamaserver runs the embedded llama-server (llama.cpp) that
// computes embeddings locally (ADR 0014).
//
// The build embeds, for its target, an archive holding llama-server and the
// shared libraries it loads, with a manifest of their SHA-256
// (tools/fetchllama writes both). On first use the archive is extracted into
// Kleia's data folder; every file is checked against the manifest before each
// start. The Server starts the process on the first request, waits for
// /health, and stops it after an idle delay; no orphan survives Kleia.
package llamaserver

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Names of the payload files, in the embedded folder of the target.
const (
	ManifestName = "manifest.json"
	ArchiveName  = "runtime.tar.gz"
)

// ErrRuntimeMissing means this build embeds no llama-server (a developer build
// made without tools/fetchllama, or a target without a pinned archive).
var ErrRuntimeMissing = errors.New("llamaserver: no embedded runtime in this build")

// ErrRuntimeCorrupted means a file of the runtime does not match the manifest.
var ErrRuntimeCorrupted = errors.New("llamaserver: runtime does not match its manifest")

// Manifest lists the files of the embedded runtime.
type Manifest struct {
	Build      string         `json:"build"`
	Target     string         `json:"target"` // GOOS_GOARCH
	Executable string         `json:"executable"`
	Files      []ManifestFile `json:"files"`
}

// ManifestFile is a file of the runtime: a regular file with its SHA-256,
// or a symbolic link to another file of the runtime.
type ManifestFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256,omitempty"`
	Link   string `json:"link,omitempty"`
}

// Format of an official archive.
type Format int

// Formats of the official archives.
const (
	TarGz Format = iota
	Zip
)

// FormatOf guesses the format of an archive from its URL.
func FormatOf(url string) Format {
	if strings.HasSuffix(url, ".zip") {
		return Zip
	}
	return TarGz
}

var sharedLib = regexp.MustCompile(`(\.so(\.\d+)*|\.dylib|\.dll)$`)

// keep tells whether a file of an official archive belongs to the runtime:
// llama-server, the shared libraries it loads (the CPU backends included:
// ggml loads them at run time) and the license. The libraries of the other
// tools ("…-impl" other than llama-server's) are left out.
func keep(name string) bool {
	switch {
	case name == "llama-server" || name == "llama-server.exe" || name == "LICENSE":
		return true
	case !sharedLib.MatchString(name):
		return false
	case strings.Contains(name, "-impl"):
		return strings.HasPrefix(strings.TrimPrefix(name, "lib"), "llama-server-impl")
	}
	return true
}

type packedFile struct {
	name string
	data []byte
	link string
}

// Pack reads an official archive of target, keeps the runtime's files and
// writes the payload (ManifestName and ArchiveName) into out. The archive
// written is deterministic: sorted names, no time stamps.
func Pack(archive []byte, format Format, target, out string) (Manifest, error) {
	var files []packedFile
	var err error
	switch format {
	case Zip:
		files, err = readZip(archive)
	case TarGz:
		files, err = readTarGz(archive)
	}
	if err != nil {
		return Manifest{}, err
	}
	slices.SortFunc(files, func(a, b packedFile) int { return strings.Compare(a.name, b.name) })
	m := Manifest{Build: Build, Target: target}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if f.name == "llama-server" || f.name == "llama-server.exe" {
			m.Executable = f.name
		}
		entry := ManifestFile{Name: f.name, Link: f.link}
		hdr := &tar.Header{Name: f.name, Mode: 0o755, Format: tar.FormatPAX}
		if f.link != "" {
			hdr.Typeflag, hdr.Linkname = tar.TypeSymlink, f.link
		} else {
			sum := sha256.Sum256(f.data)
			entry.SHA256 = hex.EncodeToString(sum[:])
			hdr.Typeflag, hdr.Size = tar.TypeReg, int64(len(f.data))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return Manifest{}, fmt.Errorf("llamaserver: pack %s: %w", f.name, err)
		}
		if _, err := tw.Write(f.data); err != nil {
			return Manifest{}, fmt.Errorf("llamaserver: pack %s: %w", f.name, err)
		}
		m.Files = append(m.Files, entry)
	}
	if m.Executable == "" {
		return Manifest{}, errors.New("llamaserver: no llama-server in the archive")
	}
	if err := tw.Close(); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: pack: %w", err)
	}
	if err := gz.Close(); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: pack: %w", err)
	}
	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: manifest: %w", err)
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, ArchiveName), buf.Bytes(), 0o600); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: %w", err)
	}
	if err := os.WriteFile(filepath.Join(out, ManifestName), manifest, 0o600); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: %w", err)
	}
	return m, nil
}

func readTarGz(archive []byte) ([]packedFile, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("llamaserver: archive: %w", err)
	}
	tr := tar.NewReader(gz)
	var out []packedFile
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("llamaserver: archive: %w", err)
		}
		name := path.Base(hdr.Name)
		if !keep(name) {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeSymlink:
			out = append(out, packedFile{name: name, link: path.Base(hdr.Linkname)})
		case tar.TypeReg:
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, fmt.Errorf("llamaserver: archive %s: %w", name, err)
			}
			out = append(out, packedFile{name: name, data: data})
		}
	}
}

func readZip(archive []byte) ([]packedFile, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("llamaserver: archive: %w", err)
	}
	var out []packedFile
	for _, f := range zr.File {
		name := path.Base(f.Name)
		if f.FileInfo().IsDir() || !keep(name) {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("llamaserver: archive %s: %w", name, err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			return nil, fmt.Errorf("llamaserver: archive %s: %w", name, err)
		}
		out = append(out, packedFile{name: name, data: data})
	}
	return out, nil
}

// ReadManifest reads the manifest of a payload, or ErrRuntimeMissing.
func ReadManifest(payload fs.FS) (Manifest, error) {
	data, err := fs.ReadFile(payload, ManifestName)
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, ErrRuntimeMissing
	}
	if err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("llamaserver: manifest: %w", err)
	}
	if m.Build == "" || m.Executable == "" || len(m.Files) == 0 {
		return Manifest{}, fmt.Errorf("llamaserver: incomplete manifest: %w", ErrRuntimeMissing)
	}
	return m, nil
}

// Install makes sure the runtime of payload is extracted under root, in a
// folder named after its build, and that every file matches the manifest;
// it returns the path of the executable. A missing or corrupted runtime is
// extracted again, into a temporary folder renamed into place once checked,
// so a half-written runtime is never started.
func Install(payload fs.FS, root string) (string, error) {
	m, err := ReadManifest(payload)
	if err != nil {
		return "", err
	}
	for _, f := range m.Files {
		if !safeName(f.Name) || (f.Link != "" && !safeName(f.Link)) {
			return "", fmt.Errorf("llamaserver: unsafe name %q in the manifest: %w", f.Name, ErrRuntimeCorrupted)
		}
	}
	dir := filepath.Join(root, m.Build)
	exe := filepath.Join(dir, m.Executable)
	if Verify(dir, m) == nil {
		return exe, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("llamaserver: %w", err)
	}
	tmp, err := os.MkdirTemp(root, m.Build+".tmp-")
	if err != nil {
		return "", fmt.Errorf("llamaserver: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	archive, err := payload.Open(ArchiveName)
	if err != nil {
		return "", fmt.Errorf("llamaserver: archive: %w", err)
	}
	defer func() { _ = archive.Close() }()
	if err := extract(archive, tmp, m); err != nil {
		return "", err
	}
	if err := Verify(tmp, m); err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("llamaserver: removing the old runtime: %w", err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return "", fmt.Errorf("llamaserver: %w", err)
	}
	return exe, nil
}

// safeName accepts a bare file name: no separator, no "..".
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && filepath.Base(name) == name
}

func extract(archive io.Reader, dir string, m Manifest) error {
	known := map[string]ManifestFile{}
	for _, f := range m.Files {
		known[f.Name] = f
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("llamaserver: archive: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("llamaserver: archive: %w", err)
		}
		f, ok := known[hdr.Name]
		if !ok {
			return fmt.Errorf("llamaserver: %q is not in the manifest: %w", hdr.Name, ErrRuntimeCorrupted)
		}
		target := filepath.Join(dir, f.Name)
		if f.Link != "" {
			if err := os.Symlink(f.Link, target); err != nil {
				return fmt.Errorf("llamaserver: %w", err)
			}
			continue
		}
		if err := writeFile(target, tr); err != nil {
			return err
		}
	}
}

func writeFile(target string, r io.Reader) error {
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // a bare name of the manifest, in our own folder
	if err != nil {
		return fmt.Errorf("llamaserver: %w", err)
	}
	if _, err := io.Copy(out, r); err != nil { //nolint:gosec // the size is bounded by the embedded archive
		_ = out.Close()
		return fmt.Errorf("llamaserver: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("llamaserver: %w", err)
	}
	return nil
}

// Verify checks every file of dir against the manifest.
func Verify(dir string, m Manifest) error {
	for _, f := range m.Files {
		p := filepath.Join(dir, f.Name)
		if f.Link != "" {
			got, err := os.Readlink(p)
			if err != nil || got != f.Link {
				return fmt.Errorf("llamaserver: link %s: %w", f.Name, ErrRuntimeCorrupted)
			}
			continue
		}
		sum, err := fileSHA256(p)
		if err != nil || sum != f.SHA256 {
			return fmt.Errorf("llamaserver: %s: %w", f.Name, ErrRuntimeCorrupted)
		}
	}
	return nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p) //nolint:gosec // a file of our own runtime folder
	if err != nil {
		return "", fmt.Errorf("llamaserver: %w", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("llamaserver: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
