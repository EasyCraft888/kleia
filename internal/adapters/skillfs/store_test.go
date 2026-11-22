package skillfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func skillMD(name string) []ports.SkillFile {
	return []ports.SkillFile{{Path: "SKILL.md", Content: []byte("---\nname: " + name + "\ndescription: d\n---\nbody\n")}}
}

func codeOf(err error) string {
	var c *errcode.Error
	if errors.As(err, &c) {
		return c.Error()
	}
	return fmt.Sprint(err)
}

func TestImportedSkillKeepsItsSource(t *testing.T) {
	changes := 0
	s := New(Deps{Dir: filepath.Join(t.TempDir(), FolderName), Changed: func() { changes++ }})
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.FixedZone("x", 3600))
	ctx := context.Background()
	if _, err := s.Create(ctx, ports.NewSkill{Files: skillMD("a"), Origin: "", Source: "a.zip", ImportedAt: at}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got.Origin != ports.SkillImported || got.Source != "a.zip" || !got.ImportedAt.Equal(at) || got.Enabled {
		t.Fatalf("%+v", got.SkillInfo)
	}
	if got.Instructions != "body\n" || !strings.HasPrefix(got.ManifestFile, "---\nname: a") {
		t.Fatalf("%q", got.Instructions)
	}
	if changes != 1 {
		t.Fatalf("%d changes", changes)
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	s := New(Deps{Dir: filepath.Join(t.TempDir(), FolderName)})
	if _, err := s.Create(ctx, ports.NewSkill{Files: skillMD("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, ports.NewSkill{Files: skillMD("b")}); err != nil {
		t.Fatal(err)
	}
	cases := map[string]error{
		"get bad name":      second(s.Get(ctx, "B")),
		"get unknown":       second(s.Get(ctx, "zz")),
		"update bad name":   second(s.Update(ctx, "B", skillMD("a"))),
		"update invalid":    second(s.Update(ctx, "a", nil)),
		"update unknown":    second(s.Update(ctx, "zz", skillMD("zz"))),
		"update onto other": second(s.Update(ctx, "a", skillMD("b"))),
		"delete bad name":   s.Delete(ctx, "B"),
		"delete unknown":    s.Delete(ctx, "zz"),
		"enable bad name":   s.SetEnabled(ctx, "B", true),
	}
	want := map[string]string{
		"get bad name": "skills.invalid_name", "get unknown": "skills.not_found",
		"update bad name": "skills.invalid_name", "update invalid": "skills.missing_manifest",
		"update unknown": "skills.not_found", "update onto other": "skills.duplicate",
		"delete bad name": "skills.invalid_name", "delete unknown": "skills.not_found",
		"enable bad name": "skills.invalid_name",
	}
	for name, err := range cases {
		if got := codeOf(err); !strings.HasPrefix(got, want[name]) {
			t.Errorf("%s: %s, want %s", name, got, want[name])
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestListWithoutFolder(t *testing.T) {
	list, err := New(Deps{Dir: filepath.Join(t.TempDir(), "none")}).List(context.Background())
	if err != nil || len(list) != 0 {
		t.Fatalf("%v %v", list, err)
	}
}

func TestUnreadableStateLosesTheStateNotTheSkills(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	s := New(Deps{Dir: dir})
	ctx := context.Background()
	if _, err := s.Create(ctx, ports.NewSkill{Files: skillMD("a"), Origin: ports.SkillCreated, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Enabled || list[0].Origin != ports.SkillImported {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestStateOfADeletedFolderIsDropped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	s := New(Deps{Dir: dir})
	ctx := context.Background()
	for _, n := range []string{"a", "b"} {
		if _, err := s.Create(ctx, ports.NewSkill{Files: skillMD(n), Origin: ports.SkillCreated}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, "a")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEnabled(ctx, "b", true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil || strings.Contains(string(data), `"a"`) {
		t.Fatalf("%s %v", data, err)
	}
}

func TestManifestNamingAnotherFolderIsRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	if err := os.MkdirAll(filepath.Join(dir, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a", "SKILL.md"), skillMD("b")[0].Content, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := codeOf(second(New(Deps{Dir: dir}).Get(context.Background(), "a"))); got != "skills.invalid_name name=b" {
		t.Fatal(got)
	}
}

func TestReadFolder(t *testing.T) {
	write := func(t *testing.T, dir, rel string, size int) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("hidden and macosx skipped", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "SKILL.md", 3)
		write(t, dir, ".git/config", 3)
		write(t, dir, "__MACOSX/x", 3)
		files, err := ReadFolder(dir)
		if err != nil || len(files) != 1 {
			t.Fatalf("%v %v", files, err)
		}
	})
	t.Run("link refused", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "SKILL.md", 3)
		if err := os.Symlink(filepath.Join(dir, "SKILL.md"), filepath.Join(dir, "l.md")); err != nil {
			t.Skip(err)
		}
		if got := codeOf(second(ReadFolder(dir))); got != "skills.invalid_file path=l.md" {
			t.Fatal(got)
		}
	})
	limits := map[string]func(t *testing.T, dir string){
		"limit=depth": func(t *testing.T, dir string) { write(t, dir, "a/b/c/d/x.md", 1) },
		"limit=file": func(t *testing.T, dir string) {
			write(t, dir, "x.md", 256<<10+1)
		},
		"limit=instructions": func(t *testing.T, dir string) { write(t, dir, "SKILL.md", 80<<10) },
		"limit=files": func(t *testing.T, dir string) {
			for i := range 51 {
				write(t, dir, fmt.Sprintf("f%02d.md", i), 1)
			}
		},
		"limit=total": func(t *testing.T, dir string) {
			for i := range 9 {
				write(t, dir, fmt.Sprintf("f%d.md", i), 256<<10)
			}
		},
	}
	for want, fill := range limits {
		t.Run(want, func(t *testing.T) {
			dir := t.TempDir()
			fill(t, dir)
			if got := codeOf(second(ReadFolder(dir))); !strings.Contains(got, want) {
				t.Fatal(got)
			}
		})
	}
	if _, err := ReadFolder(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("a missing folder must fail")
	}
}
