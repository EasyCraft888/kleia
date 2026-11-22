package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/whispercpp"
)

// redirect sends every request to the test server, keeping the path.
type redirect struct{ to *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

const revision = "0123456789abcdef0123456789abcdef01234567"

func serve(t *testing.T, status int) (*http.Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if status != http.StatusOK {
			http.Error(w, "no", status)
			return
		}
		_, _ = w.Write([]byte("content of " + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &http.Client{Transport: redirect{u}}, &asked
}

func TestPinsEveryAssetAndModelAndRewritesTheFile(t *testing.T) {
	client, asked := serve(t, http.StatusOK)
	out := filepath.Join(t.TempDir(), "release.go")
	cfg := config{Tag: "whisper-runtime-v9", Revision: revision, Out: out, Client: client}
	if err := run(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	// 6 targets x 2 programs + 3 models.
	if len(*asked) != 15 {
		t.Errorf("%d downloads: %v", len(*asked), *asked)
	}
	src, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	path := "/EasyCraft888/kleia/releases/download/whisper-runtime-v9/whisper-cli-linux_amd64.tar.gz"
	sum := sha256.Sum256([]byte("content of " + path))
	for _, want := range []string{
		`Tag = "whisper-runtime-v9"`,
		`ModelRevision = "` + revision + `"`,
		hex.EncodeToString(sum[:]),
		"Size: " + strconv.Itoa(len("content of "+path)),
		"whisper-cli-windows_arm64.zip",
		"ggerganov/whisper.cpp/resolve/" + revision + "/ggml-medium.bin",
		`File: "ggml-base.bin"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the file lacks %q", want)
		}
	}
	// A second run changes nothing: the file is a function of what is pinned.
	first := string(src)
	if err := run(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(out); string(again) != first {
		t.Error("a second run rewrote the file differently")
	}
}

func TestRefusals(t *testing.T) {
	client, asked := serve(t, http.StatusOK)
	dir := t.TempDir()
	for name, cfg := range map[string]config{
		"a branch, not a commit": {Tag: "t", Revision: "main", Out: filepath.Join(dir, "a.go"), Client: client},
		"a short commit":         {Tag: "t", Revision: "0123abc", Out: filepath.Join(dir, "b.go"), Client: client},
		"no tag":                 {Tag: "", Revision: revision, Out: filepath.Join(dir, "c.go"), Client: client},
		"a tag with a slash":     {Tag: "a/b", Revision: revision, Out: filepath.Join(dir, "d.go"), Client: client},
	} {
		if err := run(context.Background(), cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("downloaded before refusing: %v", *asked)
	}
	notFound, _ := serve(t, http.StatusNotFound)
	out := filepath.Join(dir, "e.go")
	if err := run(context.Background(), config{Tag: "t", Revision: revision, Out: out, Client: notFound}); err == nil {
		t.Error("a missing asset was pinned")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Error("a file was written although a download failed")
	}
}

func TestEmptyAndBrokenDownloads(t *testing.T) {
	empty := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer empty.Close()
	if _, err := download(context.Background(), empty.Client(), empty.URL+"/x"); err == nil {
		t.Error("an empty file was pinned")
	}
	if _, err := download(context.Background(), empty.Client(), "http://127.0.0.1:1/x"); err == nil {
		t.Error("an unreachable address was pinned")
	}
	if _, err := download(context.Background(), empty.Client(), "://bad"); err == nil {
		t.Error("a bad address was pinned")
	}
	if len(whispercpp.Releases) == 0 {
		t.Error("no target to pin")
	}
}
