// Package uploaddir keeps the toolkit gateway's uploads on disk (ADR 0084,
// gateway.UploadFiles): one file per upload in one directory
// (KLEIA_TOOLKIT_UPLOAD_DIR), named by the upload's id. An id is the
// gateway's own UUID, checked here again: no name a client sends ever
// reaches the file system, and nothing can leave the directory.
package uploaddir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/easycraft/kleia/internal/gateway"
)

// Dir is the directory of the uploads.
type Dir struct {
	path string
}

var _ gateway.UploadFiles = (*Dir)(nil)

// errInvalidID is an id that is not a canonical UUID.
var errInvalidID = errors.New("uploaddir: not an upload id")

// Open returns the directory at path, creating it (0700) when absent.
func Open(path string) (*Dir, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, fmt.Errorf("uploaddir: %w", err)
	}
	return &Dir{path: path}, nil
}

// file is the path of the upload id, a canonical UUID.
func (d *Dir) file(id string) (string, error) {
	canonical, err := gateway.ParseJobID(id)
	if err != nil || canonical != id {
		return "", fmt.Errorf("uploaddir: %q: %w", id, errInvalidID)
	}
	return filepath.Join(d.path, id), nil
}

// Create preallocates the file of id at size bytes (0600); an existing
// file is an error.
func (d *Dir) Create(id string, size int64) error {
	path, err := d.file(id)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // a canonical UUID under the directory
	if err != nil {
		return fmt.Errorf("uploaddir: create: %w", err)
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("uploaddir: preallocate: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("uploaddir: create: %w", err)
	}
	return nil
}

// WriteAt writes p at offset in the file of id.
func (d *Dir) WriteAt(id string, offset int64, p []byte) error {
	path, err := d.file(id)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0) //nolint:gosec // a canonical UUID under the directory
	if err != nil {
		return fmt.Errorf("uploaddir: open: %w", err)
	}
	if _, err := f.WriteAt(p, offset); err != nil {
		_ = f.Close()
		return fmt.Errorf("uploaddir: write: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("uploaddir: write: %w", err)
	}
	return nil
}

// Read returns the file of id.
func (d *Dir) Read(id string) ([]byte, error) {
	path, err := d.file(id)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // a canonical UUID under the directory
	if err != nil {
		return nil, fmt.Errorf("uploaddir: read: %w", err)
	}
	return data, nil
}

// Remove deletes the file of id; an absent one is no error.
func (d *Dir) Remove(id string) error {
	path, err := d.file(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("uploaddir: remove: %w", err)
	}
	return nil
}

// List returns the ids of the uploads; any other entry is left out.
func (d *Dir) List() ([]string, error) {
	entries, err := os.ReadDir(d.path)
	if err != nil {
		return nil, fmt.Errorf("uploaddir: list: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if _, err := d.file(e.Name()); err == nil && e.Type().IsRegular() {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

// Usage is the sum of the uploads' sizes, as preallocated.
func (d *Dir) Usage() (int64, error) {
	ids, err := d.List()
	if err != nil {
		return 0, err
	}
	var total int64
	for _, id := range ids {
		info, err := os.Stat(filepath.Join(d.path, id))
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed meanwhile
		}
		if err != nil {
			return 0, fmt.Errorf("uploaddir: usage: %w", err)
		}
		total += info.Size()
	}
	return total, nil
}
