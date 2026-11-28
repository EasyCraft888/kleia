package wails

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
)

// ProjectItemsDeps are what the items of the projects are kept in (E30-7,
// ADR 0082 § Notes, tasks and memory).
type ProjectItemsDeps struct {
	// Projects tells which projects exist.
	Projects ports.ProjectStore
	// Notes, Tasks and Memories are the stores the tools and the panels
	// share (the notes and memories as Kleia writes to them, so a move is
	// indexed again).
	Notes    ports.NoteStore
	Tasks    *todo.Store
	Memories ports.MemoryStore
	// NotesChanged, if set, is called after a note moved, as the notes view
	// calls its own (notes:changed). The task file signals its own changes.
	NotesChanged func()
}

// ProjectItemsService is what the interface shows and changes of the
// notes, tasks and memories of the projects: the Items section of a
// project's page, and "move to project" in the Notes, Tasks and Memory
// panels. A user action only: no tool reaches it, the model never sets an
// item's project.
type ProjectItemsService struct {
	d ProjectItemsDeps
}

// NewProjectItemsService creates the service.
func NewProjectItemsService(d ProjectItemsDeps) *ProjectItemsService {
	return &ProjectItemsService{d: d}
}

// ProjectItemsView are the items attached to a project.
type ProjectItemsView struct {
	Notes    []notes.Summary `json:"notes"`
	Tasks    []todo.Task     `json:"tasks"`
	Memories []MemoryView    `json:"memories"`
}

// Items returns the notes (the most recently updated first), the tasks (in
// the order of the task file) and the memories (the most recent first) of a
// project. An unknown project is refused with project.not_found.
func (s *ProjectItemsService) Items(ctx context.Context, project string) (ProjectItemsView, error) {
	if err := s.exists(ctx, project); err != nil {
		return ProjectItemsView{}, err
	}
	only := ports.ProjectFilter{Project: ports.ProjectID(project)}
	all, err := s.d.Notes.List(ctx, only)
	if err != nil {
		return ProjectItemsView{}, fail(notesError(err, ""))
	}
	out := ProjectItemsView{Notes: make([]notes.Summary, 0, len(all)), Memories: []MemoryView{}}
	for _, n := range all {
		out.Notes = append(out.Notes, notes.ViewOf(n))
	}
	if out.Tasks, err = s.d.Tasks.List(todo.StatusAll, only); err != nil {
		return ProjectItemsView{}, fail(tasksError(err, ""))
	}
	memories, err := s.d.Memories.ListMemories(ctx, only)
	if err != nil {
		return ProjectItemsView{}, fail(err)
	}
	for _, m := range memories {
		out.Memories = append(out.Memories, MemoryView{
			ID: string(m.ID), Text: m.Text, CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339), Project: string(m.Project),
		})
	}
	return out, nil
}

// MoveNote attaches a note to a project, "" for none. An unknown project
// is refused with project.not_found, an unknown note with notes.not_found.
func (s *ProjectItemsService) MoveNote(ctx context.Context, id, project string) error {
	if err := s.target(ctx, project); err != nil {
		return err
	}
	to := ports.ProjectID(project)
	if _, err := s.d.Notes.Update(ctx, id, ports.NoteUpdate{Project: &to}); err != nil {
		return fail(notesError(err, id))
	}
	if s.d.NotesChanged != nil {
		s.d.NotesChanged()
	}
	return nil
}

// MoveTask attaches a task to a project, "" for none. An unknown project
// is refused with project.not_found, an unknown task with tasks.not_found.
func (s *ProjectItemsService) MoveTask(ctx context.Context, id, project string) error {
	if err := s.target(ctx, project); err != nil {
		return err
	}
	_, err := s.d.Tasks.SetProject(id, ports.ProjectID(project))
	return fail(tasksError(err, id))
}

// MoveMemory attaches a memory to a project, "" for none. An unknown
// project is refused with project.not_found, an unknown memory with
// memory.not_found.
func (s *ProjectItemsService) MoveMemory(ctx context.Context, id, project string) error {
	if err := s.target(ctx, project); err != nil {
		return err
	}
	if err := s.d.Memories.MoveMemory(ctx, ports.MemoryID(id), ports.ProjectID(project)); err != nil {
		if errors.Is(err, ports.ErrMemoryNotFound) {
			return errcode.Wrap(errcode.MemoryNotFound, err, "id", id)
		}
		return fail(err)
	}
	return nil
}

// target checks the project an item moves to: "" (none) or one that exists.
func (s *ProjectItemsService) target(ctx context.Context, project string) error {
	if project == "" {
		return nil
	}
	return s.exists(ctx, project)
}

func (s *ProjectItemsService) exists(ctx context.Context, project string) error {
	_, err := s.d.Projects.Project(ctx, ports.ProjectID(project))
	if errors.Is(err, ports.ErrProjectNotFound) {
		return errcode.Wrap(errcode.ProjectNotFound, err, "id", project)
	}
	if err != nil {
		return fail(fmt.Errorf("project %s: %w", project, err))
	}
	return nil
}
