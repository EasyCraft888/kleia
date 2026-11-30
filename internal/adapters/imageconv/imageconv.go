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
func (sips Sips) ToJPEG(ctx context.Context, data []byte) ([]byte, error) {
	if sips.Timeout <= 0 {
		sips.Timeout = DefaultTimeout
	}
	if sips.MaxOutput <= 0 {
		sips.MaxOutput = DefaultMaxOutput
	}
	if _, err := os.Stat(sips.Path); err != nil {
		return nil, fmt.Errorf("imageconv: %w", errors.Join(ports.ErrConversionUnavailable, err))
	}
	directory, err := os.MkdirTemp(sips.TempDir, "kleia-convert-")
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	defer func() { _ = os.RemoveAll(directory) }()
	input, out := filepath.Join(directory, "photo.heic"), filepath.Join(directory, "photo.jpg")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, sips.Timeout)
	defer cancel()
	// The binary is a fixed system path and the arguments are paths Kleia
	// made: nothing of the user's reaches a shell.
	command := exec.CommandContext(ctx, sips.Path, "-s", "format", "jpeg", input, "--out", out) //nolint:gosec // G204: fixed binary, own temporary paths
	// Stdout left nil (discarded by the OS); stderr kept, its tail only, for
	// the error. WaitDelay: a child holding the pipe open cannot block Wait
	// past the timeout.
	stderr := &tail{max: stderrTail}
	command.Stderr = stderr
	command.WaitDelay = 2 * time.Second
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("imageconv: sips: %w: %s", err, stderr.String())
	}
	return readBounded(out, sips.MaxOutput)
}

// stderrTail is how much of sips's error output an error keeps.
const stderrTail = 4 << 10

// tail keeps the last max bytes written to it.
type tail struct {
	max    int
	buffer []byte
}

func (tail *tail) Write(data []byte) (int, error) {
	tail.buffer = append(tail.buffer, data...)
	if over := len(tail.buffer) - tail.max; over > 0 {
		tail.buffer = append(tail.buffer[:0], tail.buffer[over:]...)
	}
	return len(data), nil
}

func (tail *tail) String() string { return strings.TrimSpace(string(tail.buffer)) }

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path) //nolint:gosec // G304: a path of our temporary folder
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("imageconv: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("imageconv: converted image over %d bytes", limit)
	}
	return data, nil
}
