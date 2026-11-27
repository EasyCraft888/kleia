//go:build unix

package vcf_test

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/easycraft/kleia/internal/modules/contacts"
)

// A FIFO as the account's file is refused, never read: it would block.
func TestAFIFOIsNotRead(t *testing.T) {
	w := newWorld(t)
	if err := syscall.Mkfifo(filepath.Join(w.dir, "Contacts", "pipe.vcf"), 0o600); err != nil {
		t.Skip(err)
	}
	if _, err := w.adapter(t, "Contacts/pipe.vcf").Groups(context.Background()); !errors.Is(err, contacts.ErrUnreachable) {
		t.Errorf("fifo: %v", err)
	}
	// In a folder it is left out.
	if _, err := w.adapter(t, "Contacts").Groups(context.Background()); err != nil {
		t.Errorf("folder: %v", err)
	}
}
