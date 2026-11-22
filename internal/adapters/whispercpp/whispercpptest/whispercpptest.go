// Package whispercpptest builds the fake whisper-cli and ffmpeg of the tests
// (fakewhisper) and packs them as the release archives of the runtime.
package whispercpptest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

var (
	once  sync.Once
	built string
	err   error
)

// Build compiles the fake once per test binary and returns its path.
func Build() (string, error) {
	once.Do(func() {
		dir, mkErr := os.MkdirTemp("", "kleia-fakewhisper-")
		if mkErr != nil {
			err = mkErr
			return
		}
		name := "fakewhisper"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		built = filepath.Join(dir, name)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		const pkg = "github.com/easycraft/kleia/internal/adapters/whispercpp/whispercpptest/fakewhisper"
		cmd := exec.CommandContext(ctx, "go", "build", "-o", built, pkg) //nolint:gosec // a temporary path of ours
		if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
			err = fmt.Errorf("building the fake: %w\n%s", buildErr, out)
		}
	})
	return built, err
}

// Archive packs the fake as the release archive of a program: the
// executable under its name ("whisper-cli", "ffmpeg", with ".exe" on
// Windows) and a licence, in a tar.gz, or in a zip when zipped.
func Archive(exe, program string, zipped bool) ([]byte, error) {
	data, err := os.ReadFile(exe) //nolint:gosec // built by Build
	if err != nil {
		return nil, fmt.Errorf("reading the fake: %w", err)
	}
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	files := []struct {
		name string
		data []byte
		mode int64
	}{{program, data, 0o755}, {"LICENSE", []byte("LGPL"), 0o644}}
	var buf bytes.Buffer
	if zipped {
		zw := zip.NewWriter(&buf)
		for _, f := range files {
			w, err := zw.Create("pkg/" + f.name)
			if err != nil {
				return nil, fmt.Errorf("packing: %w", err)
			}
			if _, err := w.Write(f.data); err != nil {
				return nil, fmt.Errorf("packing: %w", err)
			}
		}
		if err := zw.Close(); err != nil {
			return nil, fmt.Errorf("packing: %w", err)
		}
		return buf.Bytes(), nil
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		hdr := &tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, fmt.Errorf("packing: %w", err)
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, fmt.Errorf("packing: %w", err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("packing: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, fmt.Errorf("packing: %w", err)
	}
	return buf.Bytes(), nil
}

// Sum is the hex SHA-256 of data: the pin of an archive or of a model.
func Sum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// Call is one run of a fake, as it recorded it.
type Call struct {
	Input    string `json:"input"`
	Output   string `json:"output"`
	Model    string `json:"model"`
	Language string `json:"language"`
	Rate     int    `json:"rate"`
	Channels int    `json:"channels"`
	// Sum is the hex SHA-256 of the input of ffmpeg.
	Sum string `json:"sum"`
	// Args is the command line the program was given.
	Args []string `json:"args"`
}

// Calls reads what a fake program ("ffmpeg" or "whisper-cli") recorded in
// the folder it was given as FAKE_RECORD_DIR.
func Calls(dir, program string) ([]Call, error) {
	data, readErr := os.ReadFile(filepath.Join(dir, program+".jsonl")) //nolint:gosec // a folder of the test
	if os.IsNotExist(readErr) {
		return nil, nil
	}
	if readErr != nil {
		return nil, fmt.Errorf("calls: %w", readErr)
	}
	var out []Call
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var c Call
		if err := json.Unmarshal(line, &c); err != nil {
			return nil, fmt.Errorf("calls: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

// Pid is the pid a fake program wrote, or 0 when it never ran.
func Pid(dir, program string) int {
	data, readErr := os.ReadFile(filepath.Join(dir, program+".pid")) //nolint:gosec // a folder of the test
	if readErr != nil {
		return 0
	}
	var pid int
	_, _ = fmt.Sscan(string(data), &pid)
	return pid
}
