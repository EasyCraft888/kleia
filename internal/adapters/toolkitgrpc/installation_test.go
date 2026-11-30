package toolkitgrpc_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/toolkitgrpc"
	"github.com/easycraft/kleia/internal/gateway"
)

// canonical tells whether id is what the gateway accepts.
func canonical(id string) bool {
	_, err := gateway.ParseInstallation(id)
	return err == nil
}

func TestInstallationIDIsWrittenOnceAndKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "installation-id")
	id, err := toolkitgrpc.InstallationID(path)
	if err != nil || !canonical(id) {
		t.Fatalf("first: %q, %v", id, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	again, err := toolkitgrpc.InstallationID(path)
	if err != nil || again != id {
		t.Errorf("again: %q, %v, want %q", again, err, id)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestInstallationIDReadsAValidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "installation-id")
	const valid = "0b9f3c2e-6d1a-4f5b-9c7e-2a8d4e6f1b3c"
	if err := os.WriteFile(path, []byte(valid+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := toolkitgrpc.InstallationID(path); err != nil || id != valid {
		t.Errorf("%q, %v", id, err)
	}
}

func TestInstallationIDReplacesAnInvalidFile(t *testing.T) {
	for _, bad := range []string{"", "not an id", strings.ToUpper("0b9f3c2e-6d1a-4f5b-9c7e-2a8d4e6f1b3c"), "{0b9f3c2e-6d1a-4f5b-9c7e-2a8d4e6f1b3c}"} {
		path := filepath.Join(t.TempDir(), "installation-id")
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		id, err := toolkitgrpc.InstallationID(path)
		if err != nil || !canonical(id) {
			t.Errorf("%q: %q, %v", bad, id, err)
		}
		raw, _ := os.ReadFile(path)
		if strings.TrimSpace(string(raw)) != id {
			t.Errorf("%q: the file holds %q, want %q", bad, raw, id)
		}
	}
}

func TestInstallationIDFailsWhenItCannotBeWritten(t *testing.T) {
	directory := t.TempDir()
	blocker := filepath.Join(directory, "data")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if id, err := toolkitgrpc.InstallationID(filepath.Join(blocker, "installation-id")); err == nil {
		t.Errorf("written under a file: %q", id)
	}
	if _, err := toolkitgrpc.InstallationID(directory); err == nil {
		t.Error("a folder read as the id file")
	}
}
