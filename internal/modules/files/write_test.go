package files

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func decode[T any](t *testing.T, res command.Result) T {
	t.Helper()
	var out T
	if res.Status != command.StatusSuccess {
		t.Fatalf("%s: %s", res.Status, res.Note)
	}
	if err := json.Unmarshal(res.Output.Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func failed(t *testing.T, res command.Result, reason string) {
	t.Helper()
	if res.Status != command.StatusFailed || !strings.Contains(res.Note, reason) {
		t.Fatalf("%s: %q, want %q", res.Status, res.Note, reason)
	}
}

func TestDefaultsAskOnlyForDeletion(t *testing.T) {
	p, err := policy.WithDefaults(nil, Defaults()...)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]ports.PermissionLevel{
		SearchName: ports.LevelAuto, ReadName: ports.LevelAuto, CreateName: ports.LevelAuto,
		MoveName: ports.LevelAuto, DeleteName: ports.LevelConfirm,
	} {
		if got := p.Level(name).Level; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	user, err := policy.WithDefaults([]ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelAuto}}, Defaults()...)
	if err != nil {
		t.Fatal(err)
	}
	if got := user.Level(DeleteName).Level; got != ports.LevelAuto {
		t.Errorf("a rule of the user does not win: %s", got)
	}
}

func TestCreateWritesAtomicallyAndKeepsTheMode(t *testing.T) {
	f := newFixture(t)
	path := f.write(t, "a.txt", "old")
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	out := decode[CreateResult](t, f.run(t, &Create{deps: f.deps}, `{"path":"a.txt","content":"new!","overwrite":true}`))
	if out != (CreateResult{Path: path, Size: 4, Replaced: true}) {
		t.Fatalf("%+v", out)
	}
	info, err := os.Stat(path)
	// Windows keeps only a read-only bit, not POSIX modes.
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o640) {
		t.Fatalf("%v %v", info, err)
	}
	entries, err := os.ReadDir(f.root)
	if err != nil || len(entries) != 1 {
		t.Fatalf("a temporary file is left: %v %v", entries, err)
	}
}

func TestCreateRefusals(t *testing.T) {
	f := newFixture(t)
	f.write(t, "dir/a.txt", "x")
	failed(t, f.run(t, &Create{deps: f.deps}, `{"path":"dir","content":"x","overwrite":true}`), "this is a folder")
	failed(t, f.run(t, &Create{deps: f.deps}, `{"path":"dir/a.txt/b.txt","content":"x"}`), "cannot")
	f.settings.AllowedFolders = nil
	failed(t, f.run(t, &Create{deps: f.deps}, `{"path":"b.txt","content":"x"}`), "no folder is allowed")
	if res := f.run(t, &Create{deps: f.deps}, `{"path":1}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("%s", res.Status)
	}
}

func TestCreateRefusesALinkToAnotherKindOfFile(t *testing.T) {
	f := newFixture(t)
	if err := os.Symlink(filepath.Join(f.root, "missing"), filepath.Join(f.root, "dangling")); err != nil {
		t.Skip(err)
	}
	failed(t, f.run(t, &Create{deps: f.deps}, `{"path":"dangling","content":"x","overwrite":true}`), "not a regular file")
}

func TestMoveRenamesAndRefuses(t *testing.T) {
	f := newFixture(t)
	src := f.write(t, "dir/a.txt", "x")
	out := decode[MoveResult](t, f.run(t, &Move{deps: f.deps}, `{"from":"dir/a.txt","to":"dir/b.txt"}`))
	if out != (MoveResult{From: src, To: filepath.Join(f.root, "dir", "b.txt")}) {
		t.Fatalf("%+v", out)
	}
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":"dir/a.txt","to":"c.txt"}`), "cannot find the source")
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":"dir","to":"dir/sub"}`), "cannot be moved into itself")
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":".","to":"elsewhere"}`), "an allowed folder itself")
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":"dir","to":"../x"}`), "outside the allowed folders")
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":"../x","to":"x"}`), "outside the allowed folders")
	if res := f.run(t, &Move{deps: f.deps}, `{"from":1}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("%s", res.Status)
	}
	f.settings.AllowedFolders = nil
	failed(t, f.run(t, &Move{deps: f.deps}, `{"from":"dir","to":"x"}`), "no folder is allowed")
}

func TestMoveAndDeleteApplyToALinkNotToItsTarget(t *testing.T) {
	f := newFixture(t)
	target := f.write(t, "target.txt", "x")
	if err := os.Symlink(target, filepath.Join(f.root, "link")); err != nil {
		t.Skip(err)
	}
	decode[MoveResult](t, f.run(t, &Move{deps: f.deps}, `{"from":"link","to":"link2"}`))
	out := decode[DeleteResult](t, f.run(t, &Delete{deps: f.deps}, `{"paths":["link2"]}`))
	if len(out.Deleted) != 1 || out.Deleted[0] != filepath.Join(f.root, "link2") {
		t.Fatalf("%+v", out)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("the target was touched: %v", err)
	}
}

func TestDeleteChecksEveryPathFirst(t *testing.T) {
	f := newFixture(t)
	a := f.write(t, "a.txt", "x")
	if err := os.Mkdir(filepath.Join(f.root, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	failed(t, f.run(t, &Delete{deps: f.deps}, `{"paths":["a.txt","missing.txt"]}`), "cannot find it")
	failed(t, f.run(t, &Delete{deps: f.deps}, `{"paths":["a.txt","."]}`), "an allowed folder itself")
	failed(t, f.run(t, &Delete{deps: f.deps}, `{"paths":["a.txt","../x"]}`), "outside the allowed folders")
	if _, err := os.Stat(a); err != nil {
		t.Fatalf("deleted before the refusal: %v", err)
	}
	out := decode[DeleteResult](t, f.run(t, &Delete{deps: f.deps}, `{"paths":["a.txt","./a.txt","empty"]}`))
	if len(out.Deleted) != 2 {
		t.Fatalf("%+v", out)
	}
	if res := f.run(t, &Delete{deps: f.deps}, `{"paths":[]}`); res.Status != command.StatusInvalidArgs {
		t.Fatalf("%s", res.Status)
	}
	f.settings.AllowedFolders = nil
	failed(t, f.run(t, &Delete{deps: f.deps}, `{"paths":["a.txt"]}`), "no folder is allowed")
}

func TestWriteAtomicLeavesNothingOnFailure(t *testing.T) {
	dir := t.TempDir()
	if err := writeAtomic(filepath.Join(dir, "missing", "a.txt"), []byte("x"), 0o600); err == nil {
		t.Fatal("no error")
	}
	if err := os.Mkdir(filepath.Join(dir, "taken"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "taken", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(filepath.Join(dir, "taken"), []byte("x"), 0o600); err == nil {
		t.Fatal("renamed over a folder")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("a temporary file is left: %v %v", entries, err)
	}
}

func TestEntryWithoutSettings(t *testing.T) {
	if (Deps{}).isAllowedFolder(context.Background(), nil, "/") {
		t.Fatal("no settings, no allowed folder")
	}
}
