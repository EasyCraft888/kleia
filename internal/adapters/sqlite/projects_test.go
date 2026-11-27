package sqlite

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/ports"
)

func sampleProject(id ports.ProjectID, name string) ports.Project {
	at := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	return ports.Project{ID: id, Name: name, CreatedAt: at, UpdatedAt: at}
}

// Every column of the projects table, the ones of the later tickets of E30
// included, survives a write and a read.
func TestProjectRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, path := openTest(t)
	want := sampleProject("p1", "Acme")
	want.Archived = true
	want.Permissions = []ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Folders: []string{"/home/u/Acme"}, Outside: ports.LevelForbidden}},
		{Pattern: "email.send", Level: ports.LevelForbidden},
	}
	want.ContaminatedGrants = []ports.Grant{{Tool: "files.read"}}
	want.Scope, want.Folders, want.Instructions = "s-acme", []string{"/home/u/Acme"}, "Answer in French."
	want.Provider, want.Model = "anthropic", "claude-sonnet-5-5"
	if err := s.CreateProject(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	got, err := s2.Project(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	got.CreatedAt, got.UpdatedAt = got.CreatedAt.UTC(), got.UpdatedAt.UTC()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestProjectsByNameAndUnknown(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	for _, p := range []ports.Project{sampleProject("p1", "globex"), sampleProject("p2", "Acme")} {
		if err := s.CreateProject(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.Projects(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "Acme" || list[1].Name != "globex" || list[0].Folders != nil {
		t.Fatalf("projects = %+v, %v", list, err)
	}
	if _, err := s.Project(ctx, "nope"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := s.UpdateProject(ctx, "nope", func(*ports.Project) error { return nil }); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("update unknown: %v", err)
	}
	if err := s.DeleteProject(ctx, "nope"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("delete unknown: %v", err)
	}
	if err := s.CreateProject(ctx, sampleProject("p1", "Again")); err == nil {
		t.Fatal("an id is never reused")
	}
}

// A failed change saves nothing; a change cannot move the project to
// another id.
func TestUpdateProject(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if err := s.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if _, err := s.UpdateProject(ctx, "p1", func(p *ports.Project) error { p.Name = "Lost"; return boom }); !errors.Is(err, boom) {
		t.Fatalf("change error: %v", err)
	}
	got, err := s.UpdateProject(ctx, "p1", func(p *ports.Project) error {
		p.ID, p.Scope = "other", "s-1"
		return nil
	})
	if err != nil || got.ID != "p1" || got.Name != "Acme" || got.Scope != "s-1" {
		t.Fatalf("updated %+v, %v", got, err)
	}
	if _, err := s.Project(ctx, "other"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("moved to another id: %v", err)
	}
}

// Another write to the database landing between the read and the write of
// an update waits for it: the update takes the write lock before reading,
// so its snapshot is never stale (no SQLITE_BUSY_SNAPSHOT).
func TestUpdateProjectHoldsTheWriteLockFromItsRead(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	if err := s.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	var landed bool
	_, err := s.UpdateProject(ctx, "p1", func(p *ports.Project) error {
		go func() { other <- s.CreateProject(ctx, sampleProject("p2", "Globex")) }()
		select {
		case err := <-other:
			landed, other = true, nil
			if err != nil {
				return err
			}
		case <-time.After(200 * time.Millisecond):
		}
		p.Name = "Acme Inc"
		return nil
	})
	if err != nil || landed {
		t.Fatalf("update: %v, another write landed inside it: %v", err, landed)
	}
	if err := <-other; err != nil {
		t.Fatalf("the other write, after the update: %v", err)
	}
	if got, err := s.Project(ctx, "p1"); err != nil || got.Name != "Acme Inc" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A conversation's project is kept with its settings, read by the list and
// the search, and keeps its project from being deleted.
func TestConversationProjects(t *testing.T) {
	ctx := context.Background()
	s, _ := openTest(t)
	c := sample()
	if err := s.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetConversationSettings(ctx, c.ID, ports.ConversationSettings{Project: "p1"}); err != nil {
		t.Fatal(err)
	}
	if set, _, err := s.ConversationSettings(ctx, c.ID); err != nil || set.Project != "p1" {
		t.Fatalf("settings %+v, %v", set, err)
	}
	if ids, err := s.ConversationsOf(ctx, "p1"); err != nil || len(ids) != 1 || ids[0] != c.ID {
		t.Fatalf("conversations of p1 = %v, %v", ids, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 1 || list[0].Project != "p1" {
		t.Fatalf("list %+v, %v", list, err)
	}
	found, err := s.Search(ctx, "comité")
	if err != nil || len(found) != 1 || found[0].Project != "p1" {
		t.Fatalf("search %+v, %v", found, err)
	}
	if err := s.DeleteProject(ctx, "p1"); !errors.Is(err, ports.ErrProjectNotEmpty) {
		t.Fatalf("delete with a conversation: %v", err)
	}
	if err := s.SetConversationSettings(ctx, c.ID, ports.ConversationSettings{}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "p1"); err != nil {
		t.Fatalf("delete empty: %v", err)
	}
	if ids, err := s.ConversationsOf(ctx, "p1"); err != nil || len(ids) != 0 {
		t.Fatalf("conversations of a deleted project = %v, %v", ids, err)
	}
}
