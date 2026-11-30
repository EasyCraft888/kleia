// Package attachmentfs implements ports.AttachmentStore on the file system:
// one file per blob in the attachments folder (appdirs.Dirs.Attachments, a
// protected zone of the files module), named after the hex SHA-256 of its
// bytes and fanned out by the first two characters of the hash
// (ab/abcdef…). A blob is written to a temporary file of its folder, synced,
// then renamed into place: a blob is whole or absent (ADR 0030).
package attachmentfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// Store keeps the blobs under a folder. Writes and deletions are
// serialised: removing an empty fan-out folder never races a Put into it.
type Store struct {
	directory string
	mu        sync.Mutex
}

var _ ports.AttachmentStore = (*Store)(nil)

// New returns a store in directory (appdirs.Dirs.Attachments), created on the
// first Put.
func New(directory string) *Store { return &Store{directory: directory} }

func (store *Store) path(id string) (string, error) {
	if !attachment.IsID(id) {
		return "", fmt.Errorf("attachmentfs: invalid id %q: %w", id, ports.ErrAttachmentNotFound)
	}
	return filepath.Join(store.directory, id[:2], id), nil
}

// Put implements ports.AttachmentStore. Bytes already stored are not
// written again; their stored time is refreshed, so the startup sweep's
// grace period counts from the latest Put.
func (store *Store) Put(ctx context.Context, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("attachmentfs: %w", err)
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	path, err := store.path(id)
	if err != nil {
		return "", err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, err := os.Stat(path); err == nil {
		now := time.Now()
		if err := os.Chtimes(path, now, now); err != nil {
			return "", fmt.Errorf("attachmentfs: %w", err)
		}
		return id, nil
	}
	if err := writeAtomic(path, data); err != nil {
		return "", err
	}
	return id, nil
}

// Get implements ports.AttachmentStore.
func (store *Store) Get(ctx context.Context, id string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := store.path(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // G304: the path is built from a validated hex id
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("attachmentfs: %s: %w", id, ports.ErrAttachmentNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	return data, nil
}

// Has implements ports.AttachmentStore: one Stat, the bytes are not read.
// A malformed id is not stored.
func (store *Store) Has(ctx context.Context, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := store.path(id)
	if err != nil {
		return false, nil //nolint:nilerr // a malformed id names no blob
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("attachmentfs: %w", err)
	}
	return info.Mode().IsRegular(), nil
}

// Delete implements ports.AttachmentStore. A missing blob is not an error.
func (store *Store) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := store.path(id)
	if err != nil {
		return err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	// The fan-out folder goes once empty; one still holding a blob stays.
	_ = os.Remove(filepath.Dir(path))
	return nil
}

// List implements ports.AttachmentStore; the stored time of a blob is the
// modification time of its file. Temporary files and anything that is not a
// blob are skipped; a store never written to is empty.
func (store *Store) List(ctx context.Context) ([]ports.StoredBlob, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	var blobs []ports.StoredBlob
	err := filepath.WalkDir(store.directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if path == store.directory && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if id := entry.Name(); entry.Type().IsRegular() && attachment.IsID(id) && filepath.Base(filepath.Dir(path)) == id[:2] {
			info, err := entry.Info()
			if errors.Is(err, fs.ErrNotExist) {
				return nil // deleted meanwhile
			}
			if err != nil {
				return fmt.Errorf("blob %s: %w", id, err)
			}
			blobs = append(blobs, ports.StoredBlob{ID: id, StoredAt: info.ModTime()})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	return blobs, nil
}

func writeAtomic(path string, data []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	temporaryFile, err := os.CreateTemp(directory, ".blob-*")
	if err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	defer func() { _ = os.Remove(temporaryFile.Name()) }()
	if _, err := temporaryFile.Write(data); err != nil {
		_ = temporaryFile.Close()
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := temporaryFile.Sync(); err != nil {
		_ = temporaryFile.Close()
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := temporaryFile.Close(); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := os.Rename(temporaryFile.Name(), path); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	return nil
}
