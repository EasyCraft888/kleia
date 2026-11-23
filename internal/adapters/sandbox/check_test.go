package sandbox_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// layout creates a program, a model, a scratch folder and the application's
// protected zones, and returns a valid spec with the protected list.
func layout(t *testing.T) (ports.SandboxSpec, []string, appdirs.Dirs) {
	t.Helper()
	root := shortRoot(t)
	dirs := appdirs.In(filepath.Join(root, "Kleia"))
	exe := filepath.Join(root, "bin", "llama-server")
	model := filepath.Join(root, "models", "weights.gguf")
	for _, f := range []string{exe, model} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dirs.Sandbox, 0o700); err != nil {
		t.Fatal(err)
	}
	return ports.SandboxSpec{Executable: exe, ModelPath: model, ScratchDir: dirs.Sandbox}, dirs.Protected(), dirs
}

func wantCode(t *testing.T, err error, code errcode.Code) *errcode.Error {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v is not coded, want %s", err, code)
	}
	if coded.Code != code {
		t.Fatalf("code %s, want %s", coded.Code, code)
	}
	return coded
}

func TestCheckAcceptsAValidSpec(t *testing.T) {
	spec, protected, _ := layout(t)
	if err := sandbox.Check(spec, protected); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRefusesBeforeSpawning(t *testing.T) {
	t.Run("missing executable", func(t *testing.T) {
		spec, protected, _ := layout(t)
		spec.Executable = filepath.Join(filepath.Dir(spec.Executable), "nope")
		_ = wantCode(t, sandbox.Check(spec, protected), errcode.SandboxExecutableMissing)
	})
	t.Run("an executable that is a folder", func(t *testing.T) {
		spec, protected, _ := layout(t)
		spec.Executable = filepath.Dir(spec.Executable)
		_ = wantCode(t, sandbox.Check(spec, protected), errcode.SandboxExecutableMissing)
	})
	t.Run("missing model", func(t *testing.T) {
		spec, protected, _ := layout(t)
		spec.ModelPath = filepath.Join(filepath.Dir(spec.ModelPath), "nope.gguf")
		_ = wantCode(t, sandbox.Check(spec, protected), errcode.SandboxModelMissing)
	})
	t.Run("model in a protected zone", func(t *testing.T) {
		spec, protected, dirs := layout(t)
		if err := os.MkdirAll(dirs.Models, 0o700); err != nil {
			t.Fatal(err)
		}
		spec.ModelPath = filepath.Join(dirs.Models, "weights.gguf")
		if err := os.WriteFile(spec.ModelPath, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = wantCode(t, sandbox.Check(spec, protected), errcode.SandboxModelProtected)
	})
	t.Run("model reached through a link into a protected zone", func(t *testing.T) {
		spec, protected, dirs := layout(t)
		if err := os.MkdirAll(dirs.Data, 0o700); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(dirs.Data, "kleia.db")
		if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(filepath.Dir(spec.ModelPath), "link.gguf")
		if err := os.Symlink(target, link); err != nil {
			t.Skip(err)
		}
		spec.ModelPath = link
		_ = wantCode(t, sandbox.Check(spec, protected), errcode.SandboxModelProtected)
	})
	t.Run("empty protected list fails closed", func(t *testing.T) {
		spec, _, _ := layout(t)
		coded := wantCode(t, sandbox.Check(spec, nil), errcode.SandboxUnavailable)
		if coded.Params["os"] != runtime.GOOS {
			t.Errorf("os = %q, want %q", coded.Params["os"], runtime.GOOS)
		}
	})
}

func TestInvocationAppendsWhatKleiaSets(t *testing.T) {
	spec := ports.SandboxSpec{
		Executable: "/opt/llama-server",
		ModelPath:  "/models/w.gguf",
		ScratchDir: "/data/sandbox/run1",
		Args:       []string{"--ctx-size", "4096"},
	}
	args := sandbox.Args(spec)
	if !hasPair(args, "--ctx-size", "4096") {
		t.Errorf("the caller's arguments are lost: %v", args)
	}
	if got := lastValue(args, "--model"); got != spec.ModelPath {
		t.Errorf("--model = %q in %v", got, args)
	}
	if got := lastValue(args, "--host"); got != filepath.Join(spec.ScratchDir, "listen.sock") {
		t.Errorf("--host = %q in %v", got, args)
	}
	if got := lastValue(args, "-ngl"); got != "0" {
		t.Errorf("-ngl = %q in %v", got, args)
	}
	if !slices.Contains(args, "--offline") {
		t.Errorf("no --offline in %v", args)
	}
}

// Args cannot override --host (nor the other flags Kleia sets): whatever the
// caller passes, the last value of each is Kleia's.
func TestInvocationCannotBeOverriddenByArgs(t *testing.T) {
	spec := ports.SandboxSpec{
		Executable: "/opt/llama-server",
		ModelPath:  "/models/w.gguf",
		ScratchDir: "/data/sandbox/run1",
		Args:       []string{"--host", "0.0.0.0", "--model", "/etc/passwd", "-ngl", "99"},
	}
	args := sandbox.Args(spec)
	for flag, want := range map[string]string{
		"--host":  filepath.Join(spec.ScratchDir, "listen.sock"),
		"--model": "/models/w.gguf",
		"-ngl":    "0",
	} {
		if got := lastValue(args, flag); got != want {
			t.Errorf("%s = %q, want %q in %v", flag, got, want, args)
		}
	}
	if slices.Contains(args, "0.0.0.0") {
		t.Errorf("a caller's host survived: %v", args)
	}
}

func lastValue(args []string, flag string) string {
	v := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			v = args[i+1]
		}
	}
	return v
}

func hasPair(args []string, flag, value string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && args[i+1] == value {
			return true
		}
	}
	return false
}

// shortRoot returns a temporary folder with a short path: a unix socket path
// is limited to 104 bytes on macOS.
func shortRoot(t *testing.T) string {
	t.Helper()
	base := ""
	if _, err := os.Stat("/tmp"); err == nil {
		base = "/tmp"
	}
	root, err := os.MkdirTemp(base, "k")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	return root
}
