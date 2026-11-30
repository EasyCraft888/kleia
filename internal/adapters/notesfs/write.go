package notesfs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeAtomic writes a file through a temporary file of the same folder,
// flushed to disk then renamed: the file is either the old one or the new
// one, never a half-written one. A failure removes the temporary file.
func writeAtomic(path string, data []byte, mode fs.FileMode) (err error) {
	temporaryFile, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".kleia-*")
	if err != nil {
		return fmt.Errorf("temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = temporaryFile.Close()
			_ = os.Remove(temporaryFile.Name())
		}
	}()
	if _, err = temporaryFile.Write(data); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err = temporaryFile.Chmod(mode); err != nil {
		return fmt.Errorf("mode: %w", err)
	}
	if err = temporaryFile.Sync(); err != nil {
		return fmt.Errorf("sync: %w", err)
	}
	if err = temporaryFile.Close(); err != nil {
		return fmt.Errorf("close: %w", err)
	}
	if err = os.Rename(temporaryFile.Name(), path); err != nil {
		return fmt.Errorf("rename: %w", err)
	}
	return nil
}
