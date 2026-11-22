// Package llamaservertest builds the fake llama-server of the tests
// (fakeserver) and packs it as an embedded runtime would be.
package llamaservertest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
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

// Build compiles the fake server once per test binary and returns its path.
func Build() (string, error) {
	once.Do(func() {
		dir, mkErr := os.MkdirTemp("", "kleia-fakeserver-")
		if mkErr != nil {
			err = mkErr
			return
		}
		name := "llama-server"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		built = filepath.Join(dir, name)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		const pkg = "github.com/easycraft/kleia/internal/adapters/llamaserver/llamaservertest/fakeserver"
		cmd := exec.CommandContext(ctx, "go", "build", "-o", built, pkg) //nolint:gosec // a temporary path of ours
		if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
			err = fmt.Errorf("building the fake server: %w\n%s", buildErr, out)
		}
	})
	return built, err
}

// OfficialArchive packs the fake server as an official llama.cpp tar.gz
// archive: a top folder, the server (under the name Build gave it, .exe on
// Windows), a library, a symbolic link to it, and tools Kleia leaves out.
func OfficialArchive(exe string) ([]byte, error) {
	data, err := os.ReadFile(exe) //nolint:gosec // built by Build
	if err != nil {
		return nil, fmt.Errorf("reading the fake server: %w", err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(hdr *tar.Header, content []byte) error {
		hdr.Name = "llama-b0/" + hdr.Name
		hdr.Size = int64(len(content))
		if hdr.Typeflag == 0 {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return fmt.Errorf("header %s: %w", hdr.Name, err)
		}
		if _, err := tw.Write(content); err != nil {
			return fmt.Errorf("content %s: %w", hdr.Name, err)
		}
		return nil
	}
	for _, f := range []struct {
		hdr     tar.Header
		content []byte
	}{
		{tar.Header{Name: filepath.Base(exe), Mode: 0o755}, data},
		{tar.Header{Name: "libggml.1.0.0.dylib", Mode: 0o644}, []byte("library")},
		{tar.Header{Name: "libggml.1.dylib", Typeflag: tar.TypeSymlink, Linkname: "libggml.1.0.0.dylib"}, nil},
		{tar.Header{Name: "libllama-server-impl.dylib", Mode: 0o644}, []byte("server impl")},
		{tar.Header{Name: "libllama-cli-impl.dylib", Mode: 0o644}, []byte("left out")},
		{tar.Header{Name: "llama-cli", Mode: 0o755}, []byte("left out")},
		{tar.Header{Name: "LICENSE", Mode: 0o644}, []byte("MIT")},
	} {
		if err := add(&f.hdr, f.content); err != nil {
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
