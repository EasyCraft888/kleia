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
	dependencies ProjectItemsDeps
}

// NewProjectItemsService creates the service.
func NewProjectItemsService(dependencies ProjectItemsDeps) *ProjectItemsService {
	return &ProjectItemsService{dependencies: dependencies}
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
func (service *ProjectItemsService) Items(ctx context.Context, project string) (ProjectItemsView, error) {
	if err := service.exists(ctx, project); err != nil {
		return ProjectItemsView{}, err
	}
	only := ports.ProjectFilter{Project: ports.ProjectID(project)}
	all, err := service.dependencies.Notes.List(ctx, only)
	if err != nil {
		return ProjectItemsView{}, fail(notesError(err, ""))
	}
	out := ProjectItemsView{Notes: make([]notes.Summary, 0, len(all)), Memories: []MemoryView{}}
	for _, note := range all {
		out.Notes = append(out.Notes, notes.ViewOf(note))
	}
	if out.Tasks, err = service.dependencies.Tasks.List(todo.StatusAll, only); err != nil {
		return ProjectItemsView{}, fail(tasksError(err, ""))
	}
	memories, err := service.dependencies.Memories.ListMemories(ctx, only)
	if err != nil {
		return ProjectItemsView{}, fail(err)
	}
	for _, memory := range memories {
		out.Memories = append(out.Memories, MemoryView{
			ID: string(memory.ID), Text: memory.Text, CreatedAt: memory.CreatedAt.UTC().Format(time.RFC3339), Project: string(memory.Project),
		})
	}
	return out, nil
}

// MoveNote attaches a note to a project, "" for none. An unknown project
// is refused with project.not_found, an unknown note with notes.not_found.
func (service *ProjectItemsService) MoveNote(ctx context.Context, id, project string) error {
	if err := service.target(ctx, project); err != nil {
		return err
	}
	to := ports.ProjectID(project)
	if _, err := service.dependencies.Notes.Update(ctx, id, ports.NoteUpdate{Project: &to}); err != nil {
		return fail(notesError(err, id))
	}
	if service.dependencies.NotesChanged != nil {
		service.dependencies.NotesChanged()
	}
	return nil
}

// MoveTask attaches a task to a project, "" for none. An unknown project
// is refused with project.not_found, an unknown task with tasks.not_found.
func (service *ProjectItemsService) MoveTask(ctx context.Context, id, project string) error {
	if err := service.target(ctx, project); err != nil {
		return err
	}
	_, err := service.dependencies.Tasks.SetProject(id, ports.ProjectID(project))
	return fail(tasksError(err, id))
}

// MoveMemory attaches a memory to a project, "" for none. An unknown
// project is refused with project.not_found, an unknown memory with
// memory.not_found.
func (service *ProjectItemsService) MoveMemory(ctx context.Context, id, project string) error {
	if err := service.target(ctx, project); err != nil {
		return err
	}
	if err := service.dependencies.Memories.MoveMemory(ctx, ports.MemoryID(id), ports.ProjectID(project)); err != nil {
		if errors.Is(err, ports.ErrMemoryNotFound) {
			return errcode.Wrap(errcode.MemoryNotFound, err, "id", id)
		}
		return fail(err)
	}
	return nil
}

// target checks the project an item moves to: "" (none) or one that exists.
func (service *ProjectItemsService) target(ctx context.Context, project string) error {
	if project == "" {
		return nil
	}
	return service.exists(ctx, project)
}

func (service *ProjectItemsService) exists(ctx context.Context, project string) error {
	_, err := service.dependencies.Projects.Project(ctx, ports.ProjectID(project))
	if errors.Is(err, ports.ErrProjectNotFound) {
		return errcode.Wrap(errcode.ProjectNotFound, err, "id", project)
	}
	if err != nil {
		return fail(fmt.Errorf("project %s: %w", project, err))
	}
	return nil
}
