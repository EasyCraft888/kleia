// Command fetchllama writes the llama-server payload embedded in Kleia for a
// target (ADR 0014): it downloads the pinned official llama.cpp archive
// (internal/adapters/llamaserver.Releases), checks its SHA-256, and packs
// llama-server with its shared libraries into
// internal/adapters/llamaserver/payload/<goos>_<goarch>/.
//
// Downloads are cached in the user's cache folder; a payload already
// written for the pinned build is left as is.
//
//	go run ./tools/fetchllama -goos darwin -goarch arm64
//	go run ./tools/fetchllama -goos linux -goarch arm64 -verify bin/llamacheck-linux_arm64
//
// -verify checks that an executable built for the target embeds the
// payload of that target (its manifest, byte for byte).
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/easycraft/kleia/internal/adapters/llamaserver"
)

func main() {
	goos := flag.String("goos", runtime.GOOS, "target system")
	goarch := flag.String("goarch", runtime.GOARCH, "target architecture")
	out := flag.String("out", "internal/adapters/llamaserver/payload", "folder of the payloads")
	verify := flag.String("verify", "", "executable to check against the payload of the target")
	flag.Parse()
	if *verify != "" {
		if err := check(*verify, filepath.Join(*out, *goos+"_"+*goarch)); err != nil {
			fmt.Fprintln(os.Stderr, "fetchllama:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*goos, *goarch, *out); err != nil {
		fmt.Fprintln(os.Stderr, "fetchllama:", err)
		os.Exit(1)
	}
}

func run(goos, goarch, root string) error {
	target := goos + "_" + goarch
	rel, ok := llamaserver.Releases[target]
	if !ok {
		fmt.Printf("fetchllama: no llama-server pinned for %s, the build embeds none\n", target)
		return nil
	}
	dir := filepath.Join(root, target)
	if m, err := llamaserver.ReadManifest(os.DirFS(dir)); err == nil && m.Build == llamaserver.Build && m.Target == target {
		return nil // already written for the pinned build
	}
	archive, err := download(rel)
	if err != nil {
		return err
	}
	m, err := llamaserver.Pack(archive, llamaserver.FormatOf(rel.URL), target, dir)
	if err != nil {
		return fmt.Errorf("pack %s: %w", target, err)
	}
	fmt.Printf("fetchllama: %s %s, %d files\n", m.Build, target, len(m.Files))
	return nil
}

// check tells whether exe embeds the manifest of the payload in dir.
func check(exe, dir string) error {
	manifest, err := os.ReadFile(filepath.Join(dir, llamaserver.ManifestName)) //nolint:gosec // a payload folder of ours
	if err != nil {
		return fmt.Errorf("payload %s: %w", dir, err)
	}
	binary, err := os.ReadFile(exe) //nolint:gosec // the executable to check
	if err != nil {
		return fmt.Errorf("executable: %w", err)
	}
	if !bytes.Contains(binary, manifest) {
		return fmt.Errorf("%s does not embed the payload of %s", exe, filepath.Base(dir))
	}
	fmt.Printf("fetchllama: %s embeds the payload of %s\n", exe, filepath.Base(dir))
	return nil
}

// download returns the archive, from the cache when its checksum matches.
func download(rel llamaserver.Archive) ([]byte, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	cache := filepath.Join(cacheDir, "kleia", "llama", rel.SHA256)
	if data, err := os.ReadFile(cache); err == nil && sum(data) == rel.SHA256 { //nolint:gosec // our cache
		return data, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // a pinned URL
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rel.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", rel.URL, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rel.URL, err)
	}
	if got := sum(data); got != rel.SHA256 {
		return nil, errors.New("download " + rel.URL + ": SHA-256 " + got + ", pinned " + rel.SHA256)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o750); err == nil {
		_ = os.WriteFile(cache, data, 0o600)
	}
	return data, nil
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
