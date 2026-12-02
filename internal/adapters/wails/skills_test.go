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
	date := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if _, err := store.Create(ctx, ports.NewSkill{
		Files:  []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: a\ndescription: d\nversion: 2\nallowed-tools: x.y\n---\nbody\n")}},
		Origin: ports.SkillImported, Source: "a.zip", ImportedAt: date,
	}); err != nil {
		t.Fatal(err)
	}
	service := NewSkillsService(store)
	if err := service.SetEnabled(ctx, "a", true); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	view := list[0]
	if !view.Enabled || view.Origin != "imported" || view.Source != "a.zip" || view.ImportedAt != "2026-11-20T09:00:00Z" || view.Version != "2" || len(view.AllowedTools) != 1 {
		t.Fatalf("%+v", view)
	}
	if err := service.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	coded, ok := errcode.As(service.Delete(ctx, "a"))
	if !ok || coded.Code != errcode.SkillsNotFound {
		t.Fatalf("%v", coded)
	}
}

func TestSkillsServiceSave(t *testing.T) {
	ctx := context.Background()
	service := NewSkillsService(skillfs.New(skillfs.Deps{Dir: filepath.Join(t.TempDir(), "skills")}))
	view, err := service.Save(ctx, "", SkillDraft{Name: "a", Description: "d", Instructions: "do", Files: []SkillFileText{{Path: "r.md", Content: "r"}}})
	if err != nil || !view.Enabled || view.Origin != "created" {
		t.Fatalf("%+v %v", view, err)
	}
	detail, err := service.Get(ctx, "a")
	if err != nil || detail.Instructions != "do\n" || len(detail.Files) != 1 {
		t.Fatalf("%+v %v", detail, err)
	}
	if view, err = service.Save(ctx, "a", SkillDraft{Name: "b", Description: "d2", Instructions: "x"}); err != nil || view.Name != "b" || len(view.Resources) != 0 {
		t.Fatalf("%+v %v", view, err)
	}
	_, err = service.Save(ctx, "", SkillDraft{Name: "c", Instructions: "x"})
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SkillsInvalidManifest || coded.Params["field"] != "description" {
		t.Fatalf("%v", err)
	}
	if _, err := service.Get(ctx, "zz"); err == nil {
		t.Fatal("unknown")
	}
	if _, err := service.Save(ctx, "zz", SkillDraft{Name: "zz", Description: "d", Instructions: "x"}); err == nil {
		t.Fatal("unknown original")
	}
}

func TestSkillsServiceImportEdges(t *testing.T) {
	ctx := context.Background()
	store := skillfs.New(skillfs.Deps{Dir: filepath.Join(t.TempDir(), "skills")})
	if _, err := NewSkillsService(store).Review(ctx); err == nil {
		t.Fatal("no picker: internal")
	}
	service := NewSkillsService(store, SkillsDeps{
		Pick: func() (string, error) { return "x", nil },
		Read: func(string) ([]ports.SkillFile, error) {
			return []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: a\ndescription: d\n---\nx\n")}}, nil
		},
	})
	imported, err := service.Review(ctx)
	if err != nil || imported.Source != "x" {
		t.Fatalf("%+v %v", imported, err)
	}
	service.Discard(imported.Token)
	if _, err := service.Import(ctx, imported.Token); err == nil {
		t.Fatal("a discarded token cannot import")
	}
}
