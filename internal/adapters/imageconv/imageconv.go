// Package imageconv converts the photos Kleia does not decode (HEIC, HEIF)
// to JPEG with the platform's converter: sips, a system binary of macOS.
// Elsewhere there is none, and conversion fails with
// ports.ErrConversionUnavailable (ADR 0030).
package imageconv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

// SipsPath is where macOS installs sips.
const SipsPath = "/usr/bin/sips"

// The bounds of a conversion.
const (
	// DefaultTimeout is how long a conversion may take.
	DefaultTimeout = 30 * time.Second
	// DefaultMaxOutput bounds what is read of the converted JPEG.
	DefaultMaxOutput int64 = 64 << 20
)

// New returns the converter of the platform: sips on macOS, otherwise one
// that always fails with ports.ErrConversionUnavailable.
func New() ports.ImageConverter {
	if runtime.GOOS == "darwin" {
		return Sips{Path: SipsPath}
	}
	return Unavailable{}
}

// Unavailable is the converter of a platform without one.
type Unavailable struct{}

// ToJPEG implements ports.ImageConverter.
func (Unavailable) ToJPEG(context.Context, []byte) ([]byte, error) {
	return nil, fmt.Errorf("imageconv: %w", ports.ErrConversionUnavailable)
}

// Sips converts with the sips binary at Path, on a private temporary copy:
// no shell, a timeout, a bounded read of the result. A zero field takes its
// default.
type Sips struct {
	Path      string
	Timeout   time.Duration
	MaxOutput int64
	// TempDir is where the copies are written; "": the system's.
	TempDir string
}

// ToJPEG implements ports.ImageConverter.
func (s Sips) ToJPEG(ctx context.Context, data []byte) ([]byte, error) {
	if s.Timeout <= 0 {
		s.Timeout = DefaultTimeout
	}
	if s.MaxOutput <= 0 {
		s.MaxOutput = DefaultMaxOutput
	}
	if _, err := os.Stat(s.Path); err != nil {
		return nil, fmt.Errorf("imageconv: %w", errors.Join(ports.ErrConversionUnavailable, err))
	}
	dir, err := os.MkdirTemp(s.TempDir, "kleia-convert-")
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, out := filepath.Join(dir, "photo.heic"), filepath.Join(dir, "photo.jpg")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	// The binary is a fixed system path and the arguments are paths Kleia
	// made: nothing of the user's reaches a shell.
	cmd := exec.CommandContext(ctx, s.Path, "-s", "format", "jpeg", in, "--out", out) //nolint:gosec // G204: fixed binary, own temporary paths
	// Stdout left nil (discarded by the OS); stderr kept, its tail only, for
	// the error. WaitDelay: a child holding the pipe open cannot block Wait
	// past the timeout.
	stderr := &tail{max: stderrTail}
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("imageconv: sips: %w: %s", err, stderr.String())
	}
	return readBounded(out, s.MaxOutput)
}

// stderrTail is how much of sips's error output an error keeps.
const stderrTail = 4 << 10

// tail keeps the last max bytes written to it.
type tail struct {
	max int
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(string(t.buf)) }

func readBounded(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // G304: a path of our temporary folder
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("imageconv: converted image over %d bytes", limit)
	}
	return data, nil
}
