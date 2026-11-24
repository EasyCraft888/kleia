package sandbox_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/ports"
)

func resolved(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// confined runs a shell script under the system's sandbox.
func confined(t *testing.T, p ports.SandboxPolicy, script string) ports.ProcessResult {
	t.Helper()
	sb := sandbox.New(execrun.NewLocator(nil))
	if !sb.Available() {
		t.Skipf("no sandbox on %s", runtime.GOOS)
	}
	req, err := sb.Wrap(ports.ProcessRequest{Path: "/bin/sh", Args: []string{"-c", script}, Dir: p.Writable[0], Env: []string{"PATH=/usr/bin:/bin"}}, p)
	if err != nil {
		t.Fatal(err)
	}
	res, err := execrun.New().Run(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && strings.Contains(string(res.Stderr), "bwrap:") {
		t.Skipf("bubblewrap cannot run here: %s", res.Stderr)
	}
	return res
}

func TestWritesOnlyInTheAllowedFolders(t *testing.T) {
	allowed, outside, hidden := resolved(t), resolved(t), resolved(t)
	if err := os.WriteFile(filepath.Join(hidden, "secret"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := ports.SandboxPolicy{Writable: []string{allowed}, Hidden: []string{hidden}}
	res := confined(t, p, "echo in > "+allowed+"/a; echo out > "+outside+"/b; cat "+hidden+"/secret; exit 0")
	if _, err := os.Stat(filepath.Join(allowed, "a")); err != nil {
		t.Fatalf("no write in the allowed folder: %s", res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(outside, "b")); err == nil {
		t.Fatal("wrote outside the allowed folders")
	}
	if strings.Contains(string(res.Stdout), "s") {
		t.Fatal("read a hidden folder")
	}
}

func TestNetworkOffByDefault(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	allowed := resolved(t)
	res := confined(t, ports.SandboxPolicy{Writable: []string{allowed}},
		"curl -sS -m 3 -o /dev/null https://example.com && echo reached || echo blocked")
	if !strings.Contains(string(res.Stdout), "blocked") {
		t.Fatalf("the network was reachable: %s %s", res.Stdout, res.Stderr)
	}
}

func TestProfileAndArgs(t *testing.T) {
	prof := sandbox.Profile(ports.SandboxPolicy{Writable: []string{`/a "b"`}, Temp: "/t", Network: true})
	if strings.Contains(prof, "deny network") || !strings.Contains(prof, `(subpath "/a \"b\"")`) || !strings.Contains(prof, `(subpath "/t")`) {
		t.Fatalf("%s", prof)
	}
	args := strings.Join(sandbox.BwrapArgs(ports.SandboxPolicy{Writable: []string{"/w"}, Temp: "/t"}, "/w"), " ")
	for _, want := range []string{"--unshare-all", "--bind /w /w", "--bind /t /t", "--chdir /w"} {
		if !strings.Contains(args, want) {
			t.Fatalf("%s lacks %s", args, want)
		}
	}
	if strings.Contains(args, "--share-net") {
		t.Fatal("network shared by default")
	}
}
