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
	dir string
	mu  sync.Mutex
}

var _ ports.AttachmentStore = (*Store)(nil)

// New returns a store in dir (appdirs.Dirs.Attachments), created on the
// first Put.
func New(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path(id string) (string, error) {
	if !attachment.IsID(id) {
		return "", fmt.Errorf("attachmentfs: invalid id %q: %w", id, ports.ErrAttachmentNotFound)
	}
	return filepath.Join(s.dir, id[:2], id), nil
}

// Put implements ports.AttachmentStore. Bytes already stored are not
// written again; their stored time is refreshed, so the startup sweep's
// grace period counts from the latest Put.
func (s *Store) Put(ctx context.Context, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("attachmentfs: %w", err)
	}
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	path, err := s.path(id)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
func (s *Store) Get(ctx context.Context, id string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := s.path(id)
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
func (s *Store) Has(ctx context.Context, id string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := s.path(id)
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
func (s *Store) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	path, err := s.path(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
func (s *Store) List(ctx context.Context) ([]ports.StoredBlob, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("attachmentfs: %w", err)
	}
	var blobs []ports.StoredBlob
	err := filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == s.dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if id := d.Name(); d.Type().IsRegular() && attachment.IsID(id) && filepath.Base(filepath.Dir(path)) == id[:2] {
			info, err := d.Info()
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
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".blob-*")
	if err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("attachmentfs: %w", err)
	}
	return nil
}
