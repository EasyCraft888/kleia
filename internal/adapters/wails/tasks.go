package wails

import (
	"errors"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/todo"
)

// TasksChangedEvent tells the frontend that the task file changed, through
// the tasks view or a tool of the assistant: every tasks view reloads.
const TasksChangedEvent = "tasks:changed"

// TasksService is the tasks view of the interface, on the store the tools of
// the tasks module share. A click is a direct action of the user: no agent,
// no security core, no journal.
type TasksService struct {
	gated
	store *todo.Store
}

// NewTasksService creates the service on the store of the task file.
func NewTasksService(store *todo.Store) *TasksService {
	return &TasksService{store: store}
}

// List returns the tasks of a status: open (default when empty), done or
// all, in the order of the file.
func (s *TasksService) List(status string) ([]todo.Task, error) {
	if err := s.closed(); err != nil {
		return nil, err
	}
	tasks, err := s.store.List(status)
	if err != nil {
		return nil, fail(tasksError(err, ""))
	}
	return tasks, nil
}

// Add adds a task. An invalid one is refused with tasks.invalid.
func (s *TasksService) Add(draft todo.Draft) (todo.Task, error) {
	if err := s.closed(); err != nil {
		return todo.Task{}, err
	}
	t, err := s.store.Add(draft)
	return t, fail(tasksError(err, ""))
}

// SetDone marks a task done, or reopens it. An unknown id is refused with
// tasks.not_found.
func (s *TasksService) SetDone(id string, done bool) (todo.Task, error) {
	if err := s.closed(); err != nil {
		return todo.Task{}, err
	}
	t, err := s.store.SetDone(id, done)
	return t, fail(tasksError(err, id))
}

// Update changes the fields of a task the patch sets.
func (s *TasksService) Update(id string, patch todo.Patch) (todo.Task, error) {
	if err := s.closed(); err != nil {
		return todo.Task{}, err
	}
	t, err := s.store.Update(id, patch)
	return t, fail(tasksError(err, id))
}

// Delete removes a task.
func (s *TasksService) Delete(id string) error {
	if err := s.closed(); err != nil {
		return err
	}
	_, err := s.store.Delete(id)
	return fail(tasksError(err, id))
}

// tasksError gives a refused call its code; any other error (an unreadable
// task file…) stays internal.
func tasksError(err error, id string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, todo.ErrUnknown):
		return errcode.Wrap(errcode.TasksNotFound, err, "id", id)
	case errors.Is(err, command.ErrInvalidArgs):
		return errcode.Wrap(errcode.TasksInvalid, err)
	}
	return err
}
