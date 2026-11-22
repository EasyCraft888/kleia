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
