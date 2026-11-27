// Command pythonrt fetches the CPython-WASI archive python.run embeds
// (E13-14, ADR 0077) into internal/adapters/wasmhost/pythonrt/dist, from the
// url of its manifest, and keeps it only when its size and SHA-256 match the
// pin. An archive already there and matching is left as it is: the command
// then needs no network. It is written in Go rather than shell so that
// `task python:runtime` behaves the same on Linux, macOS and Windows.
//
// Usage:
//
//	go run ./tools/pythonrt
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wasmhost/pythonrt"
)

const dir = "internal/adapters/wasmhost/pythonrt/dist"

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "pythonrt:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	m, err := pythonrt.Pin()
	if err != nil {
		return fmt.Errorf("pin: %w", err)
	}
	target := filepath.Join(dir, pythonrt.ArchiveName)
	data, err := os.ReadFile(target) //nolint:gosec // a fixed path of the repository
	if err == nil && pythonrt.Verify(data, m) == nil {
		return nil
	}
	if data, err = download(ctx, m); err != nil {
		return err
	}
	if err := pythonrt.Verify(data, m); err != nil {
		return fmt.Errorf("download: %w", err)
	}
	// Written beside the target, then renamed: a half-written archive is
	// never taken for the runtime.
	tmp, err := os.CreateTemp(dir, archivePattern)
	if err != nil {
		return fmt.Errorf("temporary file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	fmt.Printf("pythonrt: CPython %s fetched (%d bytes, sha256 %s)\n", m.Version, m.Size, m.SHA256)
	return nil
}

// archivePattern names the temporary file of a download.
const archivePattern = ".python-*.zip"

func download(ctx context.Context, m pythonrt.Manifest) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: %s", resp.Status)
	}
	// One byte past the pinned size is enough to tell the archive is not it.
	data, err := io.ReadAll(io.LimitReader(resp.Body, m.Size+1))
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	if int64(len(data)) > m.Size {
		return nil, errors.New("download: the archive is larger than its pin")
	}
	return data, nil
}
