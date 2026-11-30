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
	when := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	return ports.Project{ID: id, Name: name, CreatedAt: when, UpdatedAt: when}
}

// Every column of the projects table, the ones of the later tickets of E30
// included, survives a write and a read.
func TestProjectRoundTrip(t *testing.T) {
	ctx := context.Background()
	store, path := openTest(t)
	want := sampleProject("p1", "Acme")
	want.Archived = true
	want.Permissions = []ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Folders: []string{"/home/u/Acme"}, Outside: ports.LevelForbidden}},
		{Pattern: "email.send", Level: ports.LevelForbidden},
	}
	want.ContaminatedGrants = []ports.Grant{{Tool: "files.read"}}
	want.Scope, want.Folders, want.Instructions = "s-acme", []string{"/home/u/Acme"}, "Answer in French."
	want.Provider, want.Model = "anthropic", "claude-sonnet-5-5"
	if err := store.CreateProject(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	got, err := reopened.Project(ctx, "p1")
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
	store, _ := openTest(t)
	for _, project := range []ports.Project{sampleProject("p1", "globex"), sampleProject("p2", "Acme")} {
		if err := store.CreateProject(ctx, project); err != nil {
			t.Fatal(err)
		}
	}
	list, err := store.Projects(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "Acme" || list[1].Name != "globex" || list[0].Folders != nil {
		t.Fatalf("projects = %+v, %v", list, err)
	}
	if _, err := store.Project(ctx, "nope"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := store.UpdateProject(ctx, "nope", func(*ports.Project) error { return nil }); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("update unknown: %v", err)
	}
	if err := store.DeleteProject(ctx, "nope"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("delete unknown: %v", err)
	}
	if err := store.CreateProject(ctx, sampleProject("p1", "Again")); err == nil {
		t.Fatal("an id is never reused")
	}
}

// A failed change saves nothing; a change cannot move the project to
// another id.
func TestUpdateProject(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	if err := store.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if _, err := store.UpdateProject(ctx, "p1", func(project *ports.Project) error { project.Name = "Lost"; return boom }); !errors.Is(err, boom) {
		t.Fatalf("change error: %v", err)
	}
	got, err := store.UpdateProject(ctx, "p1", func(project *ports.Project) error {
		project.ID, project.Scope = "other", "s-1"
		return nil
	})
	if err != nil || got.ID != "p1" || got.Name != "Acme" || got.Scope != "s-1" {
		t.Fatalf("updated %+v, %v", got, err)
	}
	if _, err := store.Project(ctx, "other"); !errors.Is(err, ports.ErrProjectNotFound) {
		t.Fatalf("moved to another id: %v", err)
	}
}

// Another write to the database landing between the read and the write of
// an update waits for it: the update takes the write lock before reading,
// so its snapshot is never stale (no SQLITE_BUSY_SNAPSHOT).
func TestUpdateProjectHoldsTheWriteLockFromItsRead(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	if err := store.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	var landed bool
	_, err := store.UpdateProject(ctx, "p1", func(project *ports.Project) error {
		go func() { other <- store.CreateProject(ctx, sampleProject("p2", "Globex")) }()
		select {
		case err := <-other:
			landed, other = true, nil
			if err != nil {
				return err
			}
		case <-time.After(200 * time.Millisecond):
		}
		project.Name = "Acme Inc"
		return nil
	})
	if err != nil || landed {
		t.Fatalf("update: %v, another write landed inside it: %v", err, landed)
	}
	if err := <-other; err != nil {
		t.Fatalf("the other write, after the update: %v", err)
	}
	if got, err := store.Project(ctx, "p1"); err != nil || got.Name != "Acme Inc" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A conversation's project is kept with its settings, read by the list and
// the search, and keeps its project from being deleted.
func TestConversationProjects(t *testing.T) {
	ctx := context.Background()
	store, _ := openTest(t)
	conversation := sample()
	if err := store.Save(ctx, conversation); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateProject(ctx, sampleProject("p1", "Acme")); err != nil {
		t.Fatal(err)
	}
	if err := store.SetConversationSettings(ctx, conversation.ID, ports.ConversationSettings{Project: "p1"}); err != nil {
		t.Fatal(err)
	}
	if set, _, err := store.ConversationSettings(ctx, conversation.ID); err != nil || set.Project != "p1" {
		t.Fatalf("settings %+v, %v", set, err)
	}
	if ids, err := store.ConversationsOf(ctx, "p1"); err != nil || len(ids) != 1 || ids[0] != conversation.ID {
		t.Fatalf("conversations of p1 = %v, %v", ids, err)
	}
	list, err := store.List(ctx)
	if err != nil || len(list) != 1 || list[0].Project != "p1" {
		t.Fatalf("list %+v, %v", list, err)
	}
	found, err := store.Search(ctx, "comité")
	if err != nil || len(found) != 1 || found[0].Project != "p1" {
		t.Fatalf("search %+v, %v", found, err)
	}
	if err := store.DeleteProject(ctx, "p1"); !errors.Is(err, ports.ErrProjectNotEmpty) {
		t.Fatalf("delete with a conversation: %v", err)
	}
	if err := store.SetConversationSettings(ctx, conversation.ID, ports.ConversationSettings{}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProject(ctx, "p1"); err != nil {
		t.Fatalf("delete empty: %v", err)
	}
	if ids, err := store.ConversationsOf(ctx, "p1"); err != nil || len(ids) != 0 {
		t.Fatalf("conversations of a deleted project = %v, %v", ids, err)
	}
}
