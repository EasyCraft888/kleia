package agentfiles_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/agentfiles"
	"github.com/easycraft/kleia/internal/domain/agentprofile"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var forbidden = []string{"memory.save"}

func digest(name string) agentprofile.Profile {
	return agentprofile.Profile{Name: name, Description: "Digests the notes.", Prompt: "Be brief.", Tools: []string{"notes.read"}}
}

func code(t *testing.T, err error, want errcode.Code, params ...string) {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != want {
		t.Fatalf("got %v, expected %s", err, want)
	}
	for i := 0; i+1 < len(params); i += 2 {
		if coded.Params[params[i]] != params[i+1] {
			t.Errorf("%s carries %v, expected %s=%s", want, coded.Params, params[i], params[i+1])
		}
	}
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// A missing folder holds no agent; a created one is a 0600 file of a 0700
// folder, read back as written; no temporary file is left behind.
func TestCreateWritesAtomicallyForTheUserAlone(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), agentfiles.FolderName)
	s := agentfiles.New(dir, forbidden)
	if got, err := s.List(ctx); err != nil || len(got) != 0 {
		t.Fatalf("a missing folder: %v, %v", got, err)
	}
	p := digest("weekly-digest")
	p.Model = "openai/gpt"
	if err := s.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); !slices.Equal(got, []string{"weekly-digest.md"}) {
		t.Errorf("the folder holds %v", got)
	}
	if runtime.GOOS != "windows" {
		dirInfo, _ := os.Stat(dir)
		fileInfo, _ := os.Stat(filepath.Join(dir, "weekly-digest.md"))
		if dirInfo.Mode().Perm() != 0o700 || fileInfo.Mode().Perm() != 0o600 {
			t.Errorf("folder %v, file %v", dirInfo.Mode().Perm(), fileInfo.Mode().Perm())
		}
	}
	got, err := s.List(ctx)
	if err != nil || len(got) != 1 || got[0].Err != nil || got[0].Profile.Model != "openai/gpt" || got[0].Name != "weekly-digest" {
		t.Fatalf("listed %+v, %v", got, err)
	}
}

// Saving refuses a taken name, a forbidden tool and an invalid profile,
// writing nothing.
func TestSaveRefusals(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := agentfiles.New(dir, forbidden)
	for _, name := range []string{"a", "b"} {
		if err := s.Create(ctx, digest(name)); err != nil {
			t.Fatal(err)
		}
	}
	code(t, s.Create(ctx, digest("a")), errcode.AgentProfileDuplicateName, "name", "a")
	greedy := digest("greedy")
	greedy.Tools = []string{"notes.read", "memory.save"}
	code(t, s.Create(ctx, greedy), errcode.AgentProfileForbiddenTool, "tool", "memory.save")
	code(t, s.Create(ctx, digest("../escape")), errcode.AgentProfileInvalidName)
	// An update onto a taken name, of an agent that does not exist, or
	// with a forbidden tool.
	code(t, s.Update(ctx, "a", digest("b")), errcode.AgentProfileDuplicateName, "name", "b")
	code(t, s.Update(ctx, "nobody", digest("nobody")), errcode.AgentProfileNotFound, "name", "nobody")
	code(t, s.Update(ctx, "../a", digest("a")), errcode.AgentProfileNotFound)
	greedy.Name = "a"
	code(t, s.Update(ctx, "a", greedy), errcode.AgentProfileForbiddenTool)
	code(t, s.Delete(ctx, "nobody"), errcode.AgentProfileNotFound)
	if got := files(t, dir); !slices.Equal(got, []string{"a.md", "b.md"}) {
		t.Errorf("the folder holds %v", got)
	}
}

// An update rewrites the file in place, or moves it to its new name.
func TestUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := agentfiles.New(dir, forbidden)
	if err := s.Create(ctx, digest("weekly")); err != nil {
		t.Fatal(err)
	}
	p := digest("weekly")
	p.Description = "Digests on Monday."
	if err := s.Update(ctx, "weekly", p); err != nil {
		t.Fatal(err)
	}
	p.Name = "monday"
	if err := s.Update(ctx, "weekly", p); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); !slices.Equal(got, []string{"monday.md"}) {
		t.Errorf("the folder holds %v", got)
	}
	got, _ := s.List(ctx)
	if len(got) != 1 || got[0].Profile.Description != "Digests on Monday." {
		t.Errorf("listed %+v", got)
	}
	if err := s.Delete(ctx, "monday"); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); len(got) != 0 {
		t.Errorf("the folder holds %v", got)
	}
}

// A file in error is listed with its code, each time as it is now; other
// files and temporary ones are not agents. A file in error can be
// overwritten by its file name.
func TestListChecksOnLoad(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	profile := func(name, tools string) string {
		return "---\nname: " + name + "\ndescription: D.\ntools: [" + tools + "]\n---\nGo.\n"
	}
	write("ok.md", profile("ok", "notes.read, calendar.read"))
	write("other.md", profile("someone", "notes.read"))
	write("greedy.md", profile("greedy", "memory.save"))
	write("broken.md", "no front matter")
	write("huge.md", profile("huge", "notes.read")+strings.Repeat("x", agentprofile.MaxSize))
	write("notes.txt", "not an agent")
	write(".ok-123456", profile("ok", "notes.read"))
	if err := os.Mkdir(filepath.Join(dir, "folder.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	s := agentfiles.New(dir, forbidden)
	got, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]errcode.Code{
		"broken": errcode.AgentProfileInvalidFormat, "greedy": errcode.AgentProfileForbiddenTool,
		"huge": errcode.AgentProfileTooLong, "ok": "", "other": errcode.AgentProfileInvalidName,
	}
	var listed []string
	for _, e := range got {
		listed = append(listed, e.Name)
		var c errcode.Code
		if coded, ok := errcode.As(e.Err); ok {
			c = coded.Code
		} else if e.Err != nil {
			t.Errorf("%s: an error without code %v", e.Name, e.Err)
		}
		if c != want[e.Name] {
			t.Errorf("%s: %v, expected %q", e.Name, e.Err, want[e.Name])
		}
	}
	if !slices.Equal(listed, []string{"broken", "greedy", "huge", "ok", "other"}) {
		t.Errorf("listed %v", listed)
	}
	if coded, _ := errcode.As(entry(got, "other").Err); coded == nil || coded.Params["name"] != "other" {
		t.Errorf("invalid name carries %v", coded)
	}
	if e := entry(got, "ok"); !slices.Equal(e.Profile.Tools, []string{"notes.read", "calendar.read"}) {
		t.Errorf("a tool missing now is kept: %v", e.Profile.Tools)
	}
	if err := s.Update(ctx, "broken", digest("fixed")); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.List(ctx); entry(got, "fixed").Err != nil || entry(got, "broken").Name != "" {
		t.Errorf("after fixing broken: %+v", got)
	}
}

func entry(entries []ports.AgentEntry, name string) ports.AgentEntry {
	for _, e := range entries {
		if e.Name == name {
			return e
		}
	}
	return ports.AgentEntry{}
}
