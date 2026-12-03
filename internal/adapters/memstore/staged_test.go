package memstore_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/memstore"
	"github.com/easycraft/kleia/internal/ports"
)

func TestAStagedFileIsHeldForItsConversationOnly(t *testing.T) {
	staged := memstore.NewStagedFiles(memstore.StagedBudget)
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
	staged := memstore.NewStagedFiles(memstore.StagedBudget)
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

// sized is a staged file of size bytes.
func sized(name string, size int) ports.CodeFile {
	return ports.CodeFile{Name: name, Data: make([]byte, size)}
}

// mustBeExpired fails unless handle answers ports.ErrStagedExpired.
func mustBeExpired(t *testing.T, staged *memstore.StagedFiles, conversation ports.ConversationID, handle string) {
	t.Helper()
	if _, err := staged.Get(conversation, handle); !errors.Is(err, ports.ErrStagedExpired) || errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("%s/%s: %v, want expired", conversation, handle, err)
	}
}

// mustBeKept fails unless handle is still staged.
func mustBeKept(t *testing.T, staged *memstore.StagedFiles, conversation ports.ConversationID, handle string) {
	t.Helper()
	if _, err := staged.Get(conversation, handle); err != nil {
		t.Fatalf("%s/%s: %v, want kept", conversation, handle, err)
	}
}

func TestTheStagedBudgetIsTwoHundredMebibytes(t *testing.T) {
	if memstore.StagedBudget != 200<<20 {
		t.Fatalf("budget %d", memstore.StagedBudget)
	}
}

func TestPastTheBudgetTheOldestFilesGoFirstAcrossConversations(t *testing.T) {
	staged := memstore.NewStagedFiles(10)
	staged.Put("chat-1", "run:r1/a", sized("a", 4))
	staged.Put("chat-2", "run:r2/b", sized("b", 4))
	staged.Put("chat-1", "run:r3/c", sized("c", 2))
	mustBeKept(t, staged, "chat-1", "run:r1/a")
	staged.Put("chat-2", "run:r4/d", sized("d", 5))
	mustBeExpired(t, staged, "chat-1", "run:r1/a")
	mustBeExpired(t, staged, "chat-2", "run:r2/b")
	mustBeKept(t, staged, "chat-1", "run:r3/c")
	mustBeKept(t, staged, "chat-2", "run:r4/d")
	if _, err := staged.Get("chat-2", "run:r1/a"); !errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("an expired handle of another conversation: %v", err)
	}
}

func TestReplacingAHandleFreesItsOldSize(t *testing.T) {
	staged := memstore.NewStagedFiles(10)
	staged.Put("chat", "run:r1/a", sized("a", 4))
	staged.Put("chat", "run:r2/b", sized("b", 6))
	staged.Put("chat", "run:r2/b", sized("b", 6))
	mustBeKept(t, staged, "chat", "run:r1/a")
	mustBeKept(t, staged, "chat", "run:r2/b")
	// The replaced handle is the newest: a is now the oldest.
	staged.Put("chat", "run:r3/c", sized("c", 1))
	mustBeExpired(t, staged, "chat", "run:r1/a")
	mustBeKept(t, staged, "chat", "run:r2/b")
	// Staging an expired handle again keeps it.
	staged.Put("chat", "run:r1/a", sized("a", 3))
	mustBeKept(t, staged, "chat", "run:r1/a")
}

func TestDroppingAConversationFreesItsFilesAndForgetsItsExpiredHandles(t *testing.T) {
	staged := memstore.NewStagedFiles(10)
	staged.Put("chat", "run:r1/a", sized("a", 5))
	staged.Put("chat", "run:r2/b", sized("b", 5))
	staged.Put("chat", "run:r3/c", sized("c", 5))
	mustBeExpired(t, staged, "chat", "run:r1/a")
	staged.Put("kept", "run:r4/d", sized("d", 5))
	staged.DropConversation("chat")
	if _, err := staged.Get("chat", "run:r1/a"); !errors.Is(err, ports.ErrStagedNotFound) {
		t.Fatalf("an expired handle of a deleted conversation: %v", err)
	}
	staged.Put("kept", "run:r5/e", sized("e", 5))
	mustBeKept(t, staged, "kept", "run:r4/d")
	mustBeKept(t, staged, "kept", "run:r5/e")
}

func TestAFileOverTheBudgetIsKeptAlone(t *testing.T) {
	staged := memstore.NewStagedFiles(10)
	staged.Put("chat", "run:r1/a", sized("a", 3))
	staged.Put("chat", "run:r2/huge", sized("huge", 11))
	mustBeExpired(t, staged, "chat", "run:r1/a")
	mustBeKept(t, staged, "chat", "run:r2/huge")
	staged.Put("chat", "run:r3/b", sized("b", 1))
	mustBeExpired(t, staged, "chat", "run:r2/huge")
	mustBeKept(t, staged, "chat", "run:r3/b")
}

func TestTheStagedFilesTakeConcurrentCalls(t *testing.T) {
	staged := memstore.NewStagedFiles(64)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conversation := ports.ConversationID(fmt.Sprintf("chat-%d", i%3))
			for round := range 50 {
				handle := fmt.Sprintf("run:%d-%d/out", i, round)
				staged.Put(conversation, handle, sized("out", 8))
				_, _ = staged.Get(conversation, handle)
				if round%17 == 0 {
					staged.DropConversation(conversation)
				}
			}
		}()
	}
	wg.Wait()
	kept := 0
	for i := range 8 {
		for round := range 50 {
			conversation := ports.ConversationID(fmt.Sprintf("chat-%d", i%3))
			if _, err := staged.Get(conversation, fmt.Sprintf("run:%d-%d/out", i, round)); err == nil {
				kept++
			}
		}
	}
	if kept > 8 {
		t.Fatalf("%d files of 8 bytes kept under a budget of 64", kept)
	}
}
