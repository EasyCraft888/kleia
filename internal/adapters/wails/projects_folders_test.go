package wails_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

func TestProjectServiceFolders(t *testing.T) {
	ctx := context.Background()
	s, events := newProjectService(t)
	p, err := s.Create(ctx, "Acme")
	if err != nil {
		t.Fatal(err)
	}
	// Without bounds, no folder is allowed, and there is no picker.
	if _, err := s.SetFolders(ctx, p.ID, []string{"/x"}); err == nil {
		t.Fatal("no allowed folder: refused")
	}
	if path, err := s.PickFolder(); err != nil || path != "" {
		t.Fatalf("no picker: %q, %v", path, err)
	}
	work := t.TempDir()
	pick := func() (string, error) { return "", errors.New("dialog") }
	s = wails.WithProjectFolders(s, func() []string { return []string{work} }, nil, pick)
	*events = nil
	got, err := s.SetFolders(ctx, p.ID, []string{filepath.Join(work, "acme")})
	if err != nil || !slices.Equal(got.Folders, []string{filepath.Join(work, "acme")}) {
		t.Fatalf("saved %+v, %v", got, err)
	}
	if !slices.Equal(*events, []string{wails.ProjectsChangedEvent}) {
		t.Fatalf("events %v", *events)
	}
	if _, err := s.SetFolders(ctx, p.ID, []string{"acme"}); func() bool {
		c, ok := errcode.As(err)
		return !ok || c.Code != errcode.ProjectFolderInvalid
	}() {
		t.Fatalf("relative: %v", err)
	}
	if _, err := s.PickFolder(); err == nil {
		t.Fatal("a failed picker fails")
	}
	// The allowed folder removed in the settings: the saved one is outside.
	if out, err := s.OutsideFolders(ctx, p.ID); err != nil || len(out) != 0 {
		t.Fatalf("all allowed: %q, %v", out, err)
	}
	s = wails.WithProjectFolders(s, func() []string { return []string{t.TempDir()} }, nil, pick)
	if out, err := s.OutsideFolders(ctx, p.ID); err != nil || !slices.Equal(out, []string{filepath.Join(work, "acme")}) {
		t.Fatalf("outside %q, %v", out, err)
	}
	if _, err := s.OutsideFolders(ctx, "nope"); err == nil {
		t.Fatal("an unknown project fails")
	}
}
