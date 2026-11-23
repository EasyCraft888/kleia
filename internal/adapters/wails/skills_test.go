package wails

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/skillfs"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestSkillsService(t *testing.T) {
	ctx := context.Background()
	store := skillfs.New(skillfs.Deps{Dir: filepath.Join(t.TempDir(), "skills")})
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if _, err := store.Create(ctx, ports.NewSkill{
		Files:  []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: a\ndescription: d\nversion: 2\nallowed-tools: x.y\n---\nbody\n")}},
		Origin: ports.SkillImported, Source: "a.zip", ImportedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	s := NewSkillsService(store)
	if err := s.SetEnabled(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	v := list[0]
	if !v.Enabled || v.Origin != "imported" || v.Source != "a.zip" || v.ImportedAt != "2026-11-20T09:00:00Z" || v.Version != "2" || len(v.AllowedTools) != 1 {
		t.Fatalf("%+v", v)
	}
	if err := s.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	coded, ok := errcode.As(s.Delete(ctx, "a"))
	if !ok || coded.Code != errcode.SkillsNotFound {
		t.Fatalf("%v", coded)
	}
}

func TestSkillsServiceSave(t *testing.T) {
	ctx := context.Background()
	s := NewSkillsService(skillfs.New(skillfs.Deps{Dir: filepath.Join(t.TempDir(), "skills")}))
	v, err := s.Save(ctx, "", SkillDraft{Name: "a", Description: "d", Instructions: "do", Files: []SkillFileText{{Path: "r.md", Content: "r"}}})
	if err != nil || !v.Enabled || v.Origin != "created" {
		t.Fatalf("%+v %v", v, err)
	}
	d, err := s.Get(ctx, "a")
	if err != nil || d.Instructions != "do\n" || len(d.Files) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if v, err = s.Save(ctx, "a", SkillDraft{Name: "b", Description: "d2", Instructions: "x"}); err != nil || v.Name != "b" || len(v.Resources) != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	_, err = s.Save(ctx, "", SkillDraft{Name: "c", Instructions: "x"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SkillsInvalidManifest || coded.Params["field"] != "description" {
		t.Fatalf("%v", err)
	}
	if _, err := s.Get(ctx, "zz"); err == nil {
		t.Fatal("unknown")
	}
	if _, err := s.Save(ctx, "zz", SkillDraft{Name: "zz", Description: "d", Instructions: "x"}); err == nil {
		t.Fatal("unknown original")
	}
}

func TestSkillsServiceImportEdges(t *testing.T) {
	ctx := context.Background()
	store := skillfs.New(skillfs.Deps{Dir: filepath.Join(t.TempDir(), "skills")})
	if _, err := NewSkillsService(store).Review(ctx); err == nil {
		t.Fatal("no picker: internal")
	}
	s := NewSkillsService(store, SkillsDeps{
		Pick: func() (string, error) { return "x", nil },
		Read: func(string) ([]ports.SkillFile, error) {
			return []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: a\ndescription: d\n---\nx\n")}}, nil
		},
	})
	r, err := s.Review(ctx)
	if err != nil || r.Source != "x" {
		t.Fatalf("%+v %v", r, err)
	}
	if err := s.Discard(r.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, r.Token); err == nil {
		t.Fatal("a discarded token cannot import")
	}
}
