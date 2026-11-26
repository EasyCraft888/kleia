package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
)

func TestALocationTooLargeToCheckIsRefused(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := linkFree(root, 4); err != nil {
		t.Fatalf("4 entries, limit 4: %v", err)
	}
	err := linkFree(root, 3)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLILocationHasLinks || c.Params["path"] != root {
		t.Fatalf("err %v, want the root named", err)
	}
}
