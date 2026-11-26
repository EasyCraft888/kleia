// Package pythonrt embeds the CPython runtime compiled to WASI that
// python.run runs (E13-14, ADR 0077): the upstream release archive, byte for
// byte, pinned by manifest.json (url, version, size, SHA-256).
//
// The archive is not in the repository: `task python:runtime` fetches it
// into dist/ and checks it against the manifest, and the build, the tests
// and CI run that task first. A tree where it was never fetched still
// compiles: Archive then returns ErrMissing, and python.run fails.
package pythonrt

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
)

// ArchiveName is the file of dist/ the archive is fetched into.
const ArchiveName = "python.zip"

// ErrMissing is returned when the archive was not fetched into dist/.
var ErrMissing = errors.New("pythonrt: the Python runtime was not fetched (task python:runtime)")

// ErrMismatch is returned when the embedded archive is not the pinned one.
var ErrMismatch = errors.New("pythonrt: the Python runtime does not match its pin")

//go:embed manifest.json
var manifest []byte

//go:embed all:dist
var dist embed.FS

// Manifest pins the archive.
type Manifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

// Pin returns the manifest.
func Pin() (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return Manifest{}, fmt.Errorf("pythonrt: manifest: %w", err)
	}
	return m, nil
}

// Archive returns the embedded archive once its size and SHA-256 match the
// manifest.
func Archive() ([]byte, Manifest, error) {
	m, err := Pin()
	if err != nil {
		return nil, Manifest{}, err
	}
	data, err := dist.ReadFile("dist/" + ArchiveName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, m, ErrMissing
	}
	if err != nil {
		return nil, m, fmt.Errorf("pythonrt: %w", err)
	}
	if err := Verify(data, m); err != nil {
		return nil, m, err
	}
	return data, m, nil
}

// Verify checks data against the manifest's size and SHA-256.
func Verify(data []byte, m Manifest) error {
	want, err := hex.DecodeString(m.SHA256)
	if err != nil || len(want) != sha256.Size {
		return fmt.Errorf("%w: the manifest's sha256 is not a SHA-256", ErrMismatch)
	}
	if int64(len(data)) != m.Size {
		return fmt.Errorf("%w: %d bytes, want %d", ErrMismatch, len(data), m.Size)
	}
	got := sha256.Sum256(data)
	if !bytes.Equal(got[:], want) {
		return fmt.Errorf("%w: sha256 %x, want %s", ErrMismatch, got, m.SHA256)
	}
	return nil
}
