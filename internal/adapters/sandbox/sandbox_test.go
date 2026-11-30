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
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return directory
}

// confined runs a shell script under the system's sandbox.
func confined(t *testing.T, policy ports.SandboxPolicy, script string) ports.ProcessResult {
	t.Helper()
	sandbox := sandbox.New(execrun.NewLocator(nil))
	if !sandbox.Available() {
		t.Skipf("no sandbox on %s", runtime.GOOS)
	}
	request, err := sandbox.Wrap(ports.ProcessRequest{Path: "/bin/sh", Args: []string{"-c", script}, Dir: policy.Writable[0], Env: []string{"PATH=/usr/bin:/bin"}}, policy)
	if err != nil {
		t.Fatal(err)
	}
	result, err := execrun.New().Run(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && strings.Contains(string(result.Stderr), "bwrap:") {
		t.Skipf("bubblewrap cannot run here: %s", result.Stderr)
	}
	return result
}

func TestWritesOnlyInTheAllowedFolders(t *testing.T) {
	allowed, outside, hidden := resolved(t), resolved(t), resolved(t)
	if err := os.WriteFile(filepath.Join(hidden, "secret"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := ports.SandboxPolicy{Writable: []string{allowed}, Hidden: []string{hidden}}
	result := confined(t, policy, "echo in > "+allowed+"/a; echo out > "+outside+"/b; cat "+hidden+"/secret; exit 0")
	if _, err := os.Stat(filepath.Join(allowed, "a")); err != nil {
		t.Fatalf("no write in the allowed folder: %s", result.Stderr)
	}
	if _, err := os.Stat(filepath.Join(outside, "b")); err == nil {
		t.Fatal("wrote outside the allowed folders")
	}
	if strings.Contains(string(result.Stdout), "s") {
		t.Fatal("read a hidden folder")
	}
}

func TestNetworkOffByDefault(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	allowed := resolved(t)
	result := confined(t, ports.SandboxPolicy{Writable: []string{allowed}},
		"curl -sS -m 3 -o /dev/null https://example.com && echo reached || echo blocked")
	if !strings.Contains(string(result.Stdout), "blocked") {
		t.Fatalf("the network was reachable: %s %s", result.Stdout, result.Stderr)
	}
}

func TestProfileAndArgs(t *testing.T) {
	profile := sandbox.Profile(ports.SandboxPolicy{Writable: []string{`/a "b"`}, Temp: "/t", Network: true})
	if strings.Contains(profile, "deny network") || !strings.Contains(profile, `(subpath "/a \"b\"")`) || !strings.Contains(profile, `(subpath "/t")`) {
		t.Fatalf("%s", profile)
	}
	arguments := strings.Join(sandbox.BwrapArgs(ports.SandboxPolicy{Writable: []string{"/w"}, Temp: "/t"}, "/w"), " ")
	for _, want := range []string{"--unshare-all", "--bind /w /w", "--bind /t /t", "--chdir /w"} {
		if !strings.Contains(arguments, want) {
			t.Fatalf("%s lacks %s", arguments, want)
		}
	}
	if strings.Contains(arguments, "--share-net") {
		t.Fatal("network shared by default")
	}
}
