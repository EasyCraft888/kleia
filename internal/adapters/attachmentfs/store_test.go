package attachmentfs_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/attachmentfs"
	"github.com/easycraft/kleia/internal/ports"
)

func TestPutGetDelete(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "attachments")
	store := attachmentfs.New(directory)
	ctx := context.Background()
	data := []byte("%PDF-1.7 report")
	id, err := store.Put(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if id != hex.EncodeToString(sum[:]) {
		t.Errorf("id %s is not the SHA-256", id)
	}
	if _, err := os.Stat(filepath.Join(directory, id[:2], id)); err != nil {
		t.Errorf("blob not fanned out: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(directory, id[:2], id), old, old); err != nil {
		t.Fatal(err)
	}
	again, err := store.Put(ctx, data)
	if err != nil || again != id {
		t.Errorf("second put: %s, %v", again, err)
	}
	// Putting the same bytes again refreshes their stored time.
	if info, err := os.Stat(filepath.Join(directory, id[:2], id)); err != nil || info.ModTime().Before(time.Now().Add(-time.Hour)) {
		t.Errorf("stored time not refreshed: %v", err)
	}
	got, err := store.Get(ctx, id)
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("get: %q, %v", got, err)
	}
	if err := store.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, id); !errors.Is(err, ports.ErrAttachmentNotFound) {
		t.Errorf("get after delete: %v", err)
	}
	if err := store.Delete(ctx, id); err != nil {
		t.Errorf("deleting a missing blob: %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, id[:2])); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty fan-out folder kept: %v", err)
	}
	entries, _ := os.ReadDir(directory)
	if len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

// An id is never a path: anything but 64 hex characters is unknown.
func TestInvalidIDs(t *testing.T) {
	store := attachmentfs.New(t.TempDir())
	ctx := context.Background()
	for _, id := range []string{"", "../../config.yaml", "AB", "zz" + string(make([]byte, 62))} {
		if _, err := store.Get(ctx, id); !errors.Is(err, ports.ErrAttachmentNotFound) {
			t.Errorf("get %q: %v", id, err)
		}
		if err := store.Delete(ctx, id); !errors.Is(err, ports.ErrAttachmentNotFound) {
			t.Errorf("delete %q: %v", id, err)
		}
	}
}

func TestCancelledContext(t *testing.T) {
	store := attachmentfs.New(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Put(ctx, []byte("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("put: %v", err)
	}
	if _, err := store.Get(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Errorf("get: %v", err)
	}
	if err := store.Delete(ctx, "x"); !errors.Is(err, context.Canceled) {
		t.Errorf("delete: %v", err)
	}
}

// A folder that cannot be created fails the Put.
func TestPutInUnwritableFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := attachmentfs.New(file).Put(context.Background(), []byte("x")); err == nil {
		t.Error("put under a file succeeded")
	}
}

func TestList(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "attachments")
	store := attachmentfs.New(directory)
	ctx := context.Background()
	if ids, err := store.List(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("empty store: %v, %v", ids, err)
	}
	first, _ := store.Put(ctx, []byte("a"))
	second, _ := store.Put(ctx, []byte("b"))
	// Neither a temporary file nor a stray file is a blob.
	_ = os.WriteFile(filepath.Join(directory, first[:2], ".blob-123"), nil, 0o600)
	_ = os.WriteFile(filepath.Join(directory, "notes.txt"), nil, 0o600)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(directory, first[:2], first), old, old); err != nil {
		t.Fatal(err)
	}
	blobs, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, blob := range blobs {
		ids = append(ids, blob.ID)
		if fresh := time.Since(blob.StoredAt) < time.Hour; fresh != (blob.ID == second) {
			t.Errorf("%s stored at %v", blob.ID, blob.StoredAt)
		}
	}
	slices.Sort(ids)
	want := []string{first, second}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Errorf("ids %v, want %v", ids, want)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.List(cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestHas(t *testing.T) {
	store := attachmentfs.New(filepath.Join(t.TempDir(), "attachments"))
	ctx := context.Background()
	id, err := store.Put(ctx, []byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		id   string
		want bool
	}{{id, true}, {strings.Repeat("0", 64), false}, {"../../config.yaml", false}} {
		if got, err := store.Has(ctx, testCase.id); err != nil || got != testCase.want {
			t.Errorf("Has(%s) = %v, %v", testCase.id, got, err)
		}
	}
	_ = store.Delete(ctx, id)
	if got, _ := store.Has(ctx, id); got {
		t.Error("deleted blob still there")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.Has(cancelled, id); err == nil {
		t.Error("cancelled context")
	}
}
