//go:build unix

package git_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// A FIFO in the repository would block Refine for ever on reading it: it
// is refused, as anything but a folder or a regular file is.
func TestAFIFOInTheRepositoryIsRefusedWithoutBlocking(t *testing.T) {
	for name, c := range map[string]struct {
		fifo func(w *world) (dir, path string)
		want errcode.Code
	}{
		"config": {func(w *world) (string, string) { return w.repo, filepath.Join(w.repo, ".git", "config") }, errcode.GitRepoOutsideFolders},
		"index":  {func(w *world) (string, string) { return w.repo, filepath.Join(w.repo, ".git", "index") }, errcode.GitRepoOutsideFolders},
		"alternates": {func(w *world) (string, string) {
			return w.repo, filepath.Join(w.repo, ".git", "objects", "info", "alternates")
		}, errcode.GitRepoOutsideFolders},
		"the .git file": {func(w *world) (string, string) {
			root := filepath.Join(w.allowed, "linked")
			write(t, filepath.Join(root, "README.md"), "x\n")
			return root, filepath.Join(root, ".git")
		}, errcode.GitNotARepository},
		"commondir": {func(w *world) (string, string) {
			root := linked(t, w, "commondir", "")
			return root, filepath.Join(w.allowed, ".worktrees", "linked", "commondir")
		}, errcode.GitRepoOutsideFolders},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			dir, path := c.fifo(w)
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := w.prepareIn(t, cli.Read, dir, "status")
				done <- err
			}()
			select {
			case err := <-done:
				wantCode(t, err, c.want)
			case <-time.After(10 * time.Second):
				t.Fatal("Refine blocks on a FIFO")
			}
		})
	}
}
