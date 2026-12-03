package memstore_test

import (
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

func TestAStagedFileIsHeldForItsConversationOnly(t *testing.T) {
	staged := memstore.NewStagedFiles()
	staged.Put("chat", "run:r1/summary.xlsx", ports.CodeFile{Name: "summary.xlsx", Data: []byte("PK")})
	file, err := staged.Get("chat", "run:r1/summary.xlsx")
	if err != nil || file.Name != "summary.xlsx" || string(file.Data) != "PK" {
		t.Fatalf("file %+v, %v", file, err)
	}
	if _, err := staged.Get("other", "run:r1/summary.xlsx"); !errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("another conversation: %v", err)
	}
	if _, err := staged.Get("chat", "run:r2/summary.xlsx"); !errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("an unknown handle: %v", err)
	}
}

func TestTheStagedFilesGoWithTheirConversation(t *testing.T) {
	staged := memstore.NewStagedFiles()
	staged.Put("chat", "run:r1/a.xlsx", ports.CodeFile{Name: "a.xlsx"})
	staged.Put("kept", "run:r2/b.xlsx", ports.CodeFile{Name: "b.xlsx"})
	staged.DropConversation("chat")
	if _, err := staged.Get("chat", "run:r1/a.xlsx"); !errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("a file of a deleted conversation: %v", err)
	}
	if _, err := staged.Get("kept", "run:r2/b.xlsx"); err != nil {
		t.Fatalf("a file of another conversation: %v", err)
	}
	if handle := ports.StagedHandle("r1", "a.xlsx"); handle != "run:r1/a.xlsx" {
		t.Fatalf("handle %s", handle)
	}
}
