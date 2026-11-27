//go:build unix

package cli

import (
	"path/filepath"
	"syscall"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
)

// A FIFO, a socket or a device is neither a folder nor a regular file: a
// destination holding one is refused.
func TestAnIrregularFileIsRefused(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skipf("no FIFO here: %v", err)
	}
	err := linkFree(root, maxLinkWalk)
	if c, ok := errcode.As(err); !ok || c.Code != errcode.CLILocationHasLinks || c.Params["path"] != pipe {
		t.Fatalf("err %v", err)
	}
}
