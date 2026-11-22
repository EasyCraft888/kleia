//go:build !darwin

package sandbox_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/errcode"
)

// Without a sandbox, nothing runs: no unsandboxed fallback (ADR 0041).
func TestStartSpawnsNothing(t *testing.T) {
	spec, protected, _ := layout(t)
	marker := filepath.Join(t.TempDir(), "spawned")
	script := "#!/bin/sh\ntouch '" + marker + "'\n"
	if err := os.WriteFile(spec.Executable, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	_, err := sandbox.New(protected).Start(context.Background(), spec)

	coded := wantCode(t, err, errcode.SandboxUnavailable)
	if coded.Params["os"] != runtime.GOOS {
		t.Errorf("os = %q, want %q", coded.Params["os"], runtime.GOOS)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the program ran: the marker file exists")
	}
}
