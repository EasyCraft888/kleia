package wails

import (
	"errors"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
)

// TasksChangedEvent tells the frontend that the task file changed, through
// the tasks view or a tool of the assistant: every tasks view reloads.
const TasksChangedEvent = "tasks:changed"

// TasksService is the tasks view of the interface, on the store the tools of
// the tasks module share. A click is a direct action of the user: no agent,
// no security core, no journal.
type TasksService struct {
	store *todo.Store
}

// NewTasksService creates the service on the store of the task file.
func NewTasksService(store *todo.Store) *TasksService {
	return &TasksService{store: store}
}

// List returns the tasks of a status: open (default when empty), done or
// all, with their project (ADR 0082), in the order of the file.
func (service *TasksService) List(status string) ([]todo.Task, error) {
	tasks, err := service.store.List(status, ports.AnyProject)
	if err != nil {
		return nil, fail(tasksError(err, ""))
	}
	return tasks, nil
}

// Add adds a task. An invalid one is refused with tasks.invalid.
func (service *TasksService) Add(draft todo.Draft) (todo.Task, error) {
	task, err := service.store.Add(draft)
	return task, fail(tasksError(err, ""))
}

// SetDone marks a task done, or reopens it. An unknown id is refused with
// tasks.not_found.
func (service *TasksService) SetDone(id string, done bool) (todo.Task, error) {
	task, err := service.store.SetDone(id, done, ports.AnyProject)
	return task, fail(tasksError(err, id))
}

// Update changes the fields of a task the patch sets.
func (service *TasksService) Update(id string, patch todo.Patch) (todo.Task, error) {
	task, err := service.store.Update(id, patch, ports.AnyProject)
	return task, fail(tasksError(err, id))
}

// Delete removes a task.
func (service *TasksService) Delete(id string) error {
	_, err := service.store.Delete(id, ports.AnyProject)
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
