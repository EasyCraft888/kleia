package project_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/project"
	"github.com/easycraft/kleia/internal/errcode"
)

func TestSetFolders(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	acme, err := f.svc.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	work, data := filepath.Join(home, "Work"), filepath.Join(home, "Work", "Kleia")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	bounds := project.FolderBounds{Allowed: []string{work}, Protected: []string{data}}
	p, err := f.svc.SetFolders(ctx, acme.ID, []string{" " + work + "/a/../b ", filepath.Join(work, "b"), filepath.Join(work, "c")}, bounds)
	if err != nil || !slices.Equal(p.Folders, []string{filepath.Join(work, "b"), filepath.Join(work, "c")}) {
		t.Fatalf("saved %q, %v", p.Folders, err)
	}
	for folder, want := range map[string]errcode.Code{
		filepath.Join(home, "Elsewhere"): errcode.ProjectFolderNotAllowed,
		data:                             errcode.ProjectFolderProtected,
		"b":                              errcode.ProjectFolderInvalid,
	} {
		_, err := f.svc.SetFolders(ctx, acme.ID, []string{filepath.Join(work, "d"), folder}, bounds)
		coded, ok := errcode.As(err)
		if !ok || coded.Code != want || coded.Params["folder"] != folder {
			t.Errorf("%q: %v, want %s naming it", folder, err, want)
		}
	}
	if got, _ := f.svc.Get(ctx, acme.ID); len(got.Folders) != 2 {
		t.Fatalf("a refusal saves nothing: %q", got.Folders)
	}
	if p, err := f.svc.SetFolders(ctx, acme.ID, nil, bounds); err != nil || len(p.Folders) != 0 {
		t.Fatalf("emptied: %q, %v", p.Folders, err)
	}
	if _, err := f.svc.SetFolders(ctx, "nope", nil, bounds); code(err) != errcode.ProjectNotFound {
		t.Fatalf("unknown project: %v", err)
	}
}

// A saved folder the bounds no longer hold is told, so the user removes it.
func TestFolderBoundsOutside(t *testing.T) {
	home := t.TempDir()
	work, other := filepath.Join(home, "Work"), filepath.Join(home, "Other")
	b := project.FolderBounds{Allowed: []string{work}}
	got := b.Outside([]string{filepath.Join(work, "acme"), filepath.Join(other, "globex")})
	if !slices.Equal(got, []string{filepath.Join(other, "globex")}) {
		t.Fatalf("outside %q", got)
	}
	if got := b.Outside(nil); got != nil {
		t.Fatalf("none saved: %q", got)
	}
}
