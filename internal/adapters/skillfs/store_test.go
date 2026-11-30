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
	var coded *errcode.Error
	if errors.As(err, &coded) {
		return coded.Error()
	}
	return fmt.Sprint(err)
}

func TestImportedSkillKeepsItsSource(t *testing.T) {
	changes := 0
	store := New(Deps{Dir: filepath.Join(t.TempDir(), FolderName), Changed: func() { changes++ }})
	imported := time.Date(2026, 11, 22, 10, 0, 0, 0, time.FixedZone("x", 3600))
	ctx := context.Background()
	if _, err := store.Create(ctx, ports.NewSkill{Files: skillMD("a"), Origin: "", Source: "a.zip", ImportedAt: imported}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got.Origin != ports.SkillImported || got.Source != "a.zip" || !got.ImportedAt.Equal(imported) || got.Enabled {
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
	store := New(Deps{Dir: filepath.Join(t.TempDir(), FolderName)})
	if _, err := store.Create(ctx, ports.NewSkill{Files: skillMD("a")}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create(ctx, ports.NewSkill{Files: skillMD("b")}); err != nil {
		t.Fatal(err)
	}
	cases := map[string]error{
		"get bad name":      second(store.Get(ctx, "B")),
		"get unknown":       second(store.Get(ctx, "zz")),
		"update bad name":   second(store.Update(ctx, "B", skillMD("a"))),
		"update invalid":    second(store.Update(ctx, "a", nil)),
		"update unknown":    second(store.Update(ctx, "zz", skillMD("zz"))),
		"update onto other": second(store.Update(ctx, "a", skillMD("b"))),
		"delete bad name":   store.Delete(ctx, "B"),
		"delete unknown":    store.Delete(ctx, "zz"),
		"enable bad name":   store.SetEnabled(ctx, "B", true),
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
	directory := filepath.Join(t.TempDir(), FolderName)
	store := New(Deps{Dir: directory})
	ctx := context.Background()
	if _, err := store.Create(ctx, ports.NewSkill{Files: skillMD("a"), Origin: ports.SkillCreated, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, StateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].Enabled || list[0].Origin != ports.SkillImported {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestStateOfADeletedFolderIsDropped(t *testing.T) {
	directory := filepath.Join(t.TempDir(), FolderName)
	store := New(Deps{Dir: directory})
	ctx := context.Background()
	for _, name := range []string{"a", "b"} {
		if _, err := store.Create(ctx, ports.NewSkill{Files: skillMD(name), Origin: ports.SkillCreated}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(directory, "a")); err != nil {
		t.Fatal(err)
	}
	if err := store.SetEnabled(ctx, "b", true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(directory, StateFile))
	if err != nil || strings.Contains(string(data), `"a"`) {
		t.Fatalf("%s %v", data, err)
	}
}

func TestManifestNamingAnotherFolderIsRefused(t *testing.T) {
	directory := filepath.Join(t.TempDir(), FolderName)
	if err := os.MkdirAll(filepath.Join(directory, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "a", "SKILL.md"), skillMD("b")[0].Content, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := codeOf(second(New(Deps{Dir: directory}).Get(context.Background(), "a"))); got != "skills.invalid_name name=b" {
		t.Fatal(got)
	}
}

func TestReadFolder(t *testing.T) {
	write := func(t *testing.T, directory, relative string, size int) {
		t.Helper()
		path := filepath.Join(directory, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("hidden and macosx skipped", func(t *testing.T) {
		directory := t.TempDir()
		write(t, directory, "SKILL.md", 3)
		write(t, directory, ".git/config", 3)
		write(t, directory, "__MACOSX/x", 3)
		files, err := ReadFolder(directory)
		if err != nil || len(files) != 1 {
			t.Fatalf("%v %v", files, err)
		}
	})
	t.Run("link refused", func(t *testing.T) {
		directory := t.TempDir()
		write(t, directory, "SKILL.md", 3)
		if err := os.Symlink(filepath.Join(directory, "SKILL.md"), filepath.Join(directory, "l.md")); err != nil {
			t.Skip(err)
		}
		if got := codeOf(second(ReadFolder(directory))); got != "skills.invalid_file path=l.md" {
			t.Fatal(got)
		}
	})
	limits := map[string]func(t *testing.T, directory string){
		"limit=depth": func(t *testing.T, directory string) { write(t, directory, "a/b/c/d/x.md", 1) },
		"limit=file": func(t *testing.T, directory string) {
			write(t, directory, "x.md", 256<<10+1)
		},
		"limit=instructions": func(t *testing.T, directory string) { write(t, directory, "SKILL.md", 80<<10) },
		"limit=files": func(t *testing.T, directory string) {
			for i := range 51 {
				write(t, directory, fmt.Sprintf("f%02d.md", i), 1)
			}
		},
		"limit=total": func(t *testing.T, directory string) {
			for i := range 9 {
				write(t, directory, fmt.Sprintf("f%d.md", i), 256<<10)
			}
		},
	}
	for want, fill := range limits {
		t.Run(want, func(t *testing.T) {
			directory := t.TempDir()
			fill(t, directory)
			if got := codeOf(second(ReadFolder(directory))); !strings.Contains(got, want) {
				t.Fatal(got)
			}
		})
	}
	if _, err := ReadFolder(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("a missing folder must fail")
	}
}
