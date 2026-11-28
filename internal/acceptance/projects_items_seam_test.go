package acceptance_test

import (
	"context"
	"errors"
	"time"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
)

// E30-7 seam: the only place the steps reach what E30-7 creates (ADR 0082
// § Notes, tasks and memory):
//
//	itemsTools: the notes, tasks and memory tools as cmd/assistant creates
//	  them, given the lookup of a conversation's project.
//	itemsSearch: knowledge.search as cmd/assistant creates it, given the
//	  same lookup.
//	seedItem: an item kept with a project ("" for none), as the stores
//	  keep it; returns its id.
//	itemProject: the project an item is kept with.
//	moveNote: the user moving a note to a project, through the Wails
//	  service the panels call.
//	indexedItems: the notes and memories as Kleia writes to them, keeping
//	  the index in step, as cmd/assistant wraps them.
//
// Nothing else in the steps names these declarations.

// itemsKit are the stores of the items.
type itemsKit struct {
	notes    ports.NoteStore
	tasks    *todo.Store
	memories ports.MemoryStore
	projects ports.ProjectStore
}

// newItemsKit creates the stores; the task file's store, which its tools
// share, looks up the projects of the calls with lookup.
func newItemsKit(notesDir, tasksPath string, memories ports.MemoryStore, projects ports.ProjectStore,
	lookup ports.ConversationProjects, now func() time.Time,
) itemsKit {
	return itemsKit{
		notes:    notesfs.New(notesfs.Deps{Dir: notesDir, Now: now, Random: &counter{}}),
		tasks:    todo.NewStore(todo.Deps{Path: tasksPath, Projects: lookup}),
		memories: memories,
		projects: projects,
	}
}

func indexedItems(k itemsKit, ix *knowledge.Indexer, index ports.KnowledgeIndex) itemsKit {
	k.notes = knowledge.IndexedNotes(k.notes, ix, index)
	k.memories = knowledge.IndexedMemories(k.memories, ix, index)
	return k
}

func itemsTools(k itemsKit, projects ports.ConversationProjects, now func() time.Time) []command.Handler {
	out := notes.Handlers(notes.Deps{Store: k.notes, Projects: projects})
	out = append(out, k.tasks.Handlers()...)
	return append(out, memory.New(k.memories, now, nil, nil, projects)...)
}

func itemsSearch(d knowledge.SearchDeps, projects ports.ConversationProjects) command.Handler {
	d.Projects = projects
	return knowledge.NewSearch(d)
}

func seedItem(ctx context.Context, k itemsKit, kind, text string, project ports.ProjectID) (string, error) {
	switch kind {
	case "note":
		n, err := k.notes.Create(ctx, text, text, project)
		return n.ID, err
	case "task":
		t, err := k.tasks.Add(todo.Draft{Title: text, Project: project})
		return t.ID, err
	case "memory":
		id, err := k.memories.SaveMemory(ctx, ports.Memory{Text: text, CreatedAt: projectsAt, Project: project})
		return string(id), err
	}
	return "", errors.New("unknown kind " + kind)
}

func itemProject(ctx context.Context, k itemsKit, kind, id string) (ports.ProjectID, error) {
	switch kind {
	case "note":
		n, err := k.notes.Get(ctx, id)
		return n.Project, err
	case "task":
		t, err := taskOf(k, id)
		return t.Project, err
	case "memory":
		all, err := k.memories.ListMemories(ctx, ports.AnyProject)
		for _, m := range all {
			if string(m.ID) == id {
				return m.Project, err
			}
		}
		return "", errors.Join(err, errors.New("no memory "+id))
	}
	return "", errors.New("unknown kind " + kind)
}

func moveNote(ctx context.Context, k itemsKit, id string, project ports.ProjectID) error {
	svc := wails.NewProjectItemsService(wails.ProjectItemsDeps{Projects: k.projects, Notes: k.notes, Tasks: k.tasks, Memories: k.memories})
	return svc.MoveNote(ctx, id, string(project))
}

// findItem returns the id of the item of that text, whatever its project.
func findItem(ctx context.Context, k itemsKit, kind, text string) (string, error) {
	switch kind {
	case "note":
		all, err := k.notes.List(ctx, ports.AnyProject)
		for _, n := range all {
			if n.Title == text {
				return n.ID, err
			}
		}
		return "", err
	case "task":
		all, err := k.tasks.List(todo.StatusAll, ports.AnyProject)
		for _, t := range all {
			if t.Title == text {
				return t.ID, err
			}
		}
		return "", err
	case "memory":
		all, err := k.memories.ListMemories(ctx, ports.AnyProject)
		for _, m := range all {
			if m.Text == text {
				return string(m.ID), err
			}
		}
		return "", err
	}
	return "", errors.New("unknown kind " + kind)
}

// taskOf returns the task of an id, whatever its project.
func taskOf(k itemsKit, id string) (todo.Task, error) {
	all, err := k.tasks.List(todo.StatusAll, ports.AnyProject)
	for _, t := range all {
		if t.ID == id {
			return t, err
		}
	}
	return todo.Task{}, errors.Join(err, errors.New("no task "+id))
}
