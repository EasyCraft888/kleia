package files

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/easycraft/kleia/internal/ports"
)

// ErrTooLarge marks a file over the size the reader takes.
var ErrTooLarge = errors.New("the file is too large")

// Loaded is a file read whole for another tool, as files.read reads it.
type Loaded struct {
	// Path is the resolved absolute path.
	Path string
	Data []byte
	// Downloaded marks a file that came from the Internet: external
	// content, as files.read raises it.
	Downloaded bool
	// Sources are the taint sources of reading it: ports.SourceArtifact for
	// an artifact whose reading contaminates (ADR 0088).
	Sources []ports.TaintSource
}

// Load reads the whole file at path for another tool, as files.read reads
// it: resolved and checked by the guard (a refusal wraps ErrRefused, its
// reason in English), told downloaded or not, and its artifact origin
// asked. A file over limit bytes wraps ErrTooLarge; nothing is read of it.
// code.run reads its inputs through it (ADR 0087).
func (d Deps) Load(ctx context.Context, path string, limit int64) (Loaded, error) {
	resolved, err := d.resolve(path)
	if err != nil {
		return Loaded{}, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return Loaded{}, fmt.Errorf("%s: cannot read the file: %w", path, err)
	}
	if info.IsDir() {
		return Loaded{}, fmt.Errorf("%s: %w", path, notText("this is a folder; name the files it holds"))
	}
	if !info.Mode().IsRegular() {
		return Loaded{}, fmt.Errorf("%s: %w", path, notText("not a regular file"))
	}
	if info.Size() > limit {
		return Loaded{}, fmt.Errorf("%s: %d bytes: %w", path, info.Size(), ErrTooLarge)
	}
	data, err := readWhole(resolved, limit)
	if err != nil {
		return Loaded{}, fmt.Errorf("%s: %w", path, err)
	}
	if int64(len(data)) > limit {
		return Loaded{}, fmt.Errorf("%s: it grew over %d bytes: %w", path, limit, ErrTooLarge)
	}
	loaded := Loaded{Path: resolved, Data: data, Downloaded: d.downloaded(resolved)}
	if d.fromArtifact(ctx, resolved, func() ([]byte, error) { return data, nil }) {
		loaded.Sources = []ports.TaintSource{ports.SourceArtifact}
	}
	return loaded, nil
}

// ReadTargets are the folders of the files another tool reads, resolved as
// Load resolves them (ADR 0079): code.run's inputs.
func (d Deps) ReadTargets(paths []string) ports.Targets {
	return d.touched(paths, nil)
}
