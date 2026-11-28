package files

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// The files tools tell the folders their calls touch (ADR 0079): every path
// resolved the way Run resolves it, before the guard checks it. A path the
// guard will refuse is still told, so a constraint never lets it run
// without asking; Run refuses it all the same.
var (
	_ command.Targeter = (*Search)(nil)
	_ command.Targeter = (*Read)(nil)
	_ command.Targeter = (*Create)(nil)
	_ command.Targeter = (*Move)(nil)
	_ command.Targeter = (*Delete)(nil)
)

// folderKinds: the files tools are bounded by folders only.
var folderKinds = []command.TargetKind{command.TargetFolders}

// TargetKinds implements command.Targeter.
func (s *Search) TargetKinds() []command.TargetKind { return folderKinds }

// TargetKinds implements command.Targeter.
func (r *Read) TargetKinds() []command.TargetKind { return folderKinds }

// TargetKinds implements command.Targeter.
func (c *Create) TargetKinds() []command.TargetKind { return folderKinds }

// TargetKinds implements command.Targeter.
func (m *Move) TargetKinds() []command.TargetKind { return folderKinds }

// TargetKinds implements command.Targeter.
func (d *Delete) TargetKinds() []command.TargetKind { return folderKinds }

// Targets implements command.Targeter: the folder searched, or every
// allowed folder.
func (s *Search) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var q query
	if err := json.Unmarshal(args, &q); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", SearchName, command.ErrInvalidArgs)
	}
	if q.Folder != "" {
		return s.deps.touched(ctx, []string{q.Folder}, nil), nil
	}
	allowed, err := s.deps.allowed(ctx)
	if err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", SearchName, err)
	}
	return s.deps.touched(ctx, allowed, nil), nil
}

// Targets implements command.Targeter: the file read.
func (r *Read) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", ReadName, command.ErrInvalidArgs)
	}
	return r.deps.touched(ctx, []string{in.Path}, nil), nil
}

// Targets implements command.Targeter: the file written.
func (c *Create) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", CreateName, command.ErrInvalidArgs)
	}
	return c.deps.touched(ctx, []string{in.Path}, nil), nil
}

// Targets implements command.Targeter: the entry moved and where it goes.
func (m *Move) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", MoveName, command.ErrInvalidArgs)
	}
	return m.deps.touched(ctx, []string{in.To}, []string{in.From}), nil
}

// Targets implements command.Targeter: every entry deleted.
func (d *Delete) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", DeleteName, command.ErrInvalidArgs)
	}
	return d.deps.touched(ctx, nil, in.Paths), nil
}

// touched are the folders of a call's paths, resolved through the current
// guard. An entry changed in place (moved, deleted) counts twice: the path
// it resolves to, and the entry itself in its resolved parent (a link is
// changed, not its target), as entry resolves it.
func (d Deps) touched(ctx context.Context, paths, entries []string) ports.Targets {
	g, err := d.guard(ctx)
	if err != nil {
		// Unreadable folders: Run fails anyway; the paths resolve without.
		g, _ = fsguard.New(nil, nil) // never fails without folders
	}
	out := make([]string, 0, len(paths)+2*len(entries))
	for _, p := range paths {
		out = append(out, resolvePath(g, p))
	}
	for _, p := range entries {
		clean := filepath.Clean(p)
		out = append(out, resolvePath(g, p), filepath.Join(resolvePath(g, filepath.Dir(clean)), filepath.Base(clean)))
	}
	return ports.Targets{Folders: out}
}

// resolvePath is the path resolved by the guard, or as written when it
// cannot be: a relative path is then never inside a constraint.
func resolvePath(g *fsguard.Guard, path string) string {
	resolved, err := g.Resolve(path)
	if err != nil {
		return path
	}
	return resolved
}
