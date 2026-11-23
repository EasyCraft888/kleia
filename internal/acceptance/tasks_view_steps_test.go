package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/todo"
)

// tasksView is what the interface received from the tasks service (E8-5):
// the tasks, or the error of the call.
type tasksView struct {
	tasks []todo.Task
	err   error
}

// initTasksView holds the steps of the tasks view (E8-5); the world is the
// one of initTasks. The service is the bound one, on the store the tools
// share.
func initTasksView(sc *godog.ScenarioContext, world func() *tasksWorld) {
	var view *tasksView
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		view = &tasksView{}
		return ctx, nil
	})
	service := func() *wails.TasksService { return wails.NewTasksService(world().taskStore()) }
	one := func(t todo.Task, err error) {
		view.tasks, view.err = []todo.Task{t}, err
	}

	step(sc, `^the user shows the (open|done|all) tasks in the view$`, func(status string) {
		view.tasks, view.err = service().List(status)
	})
	step(sc, `^the user adds the task "([^"]*)" due "([^"]*)" with priority "([^"]*)" in the view$`,
		func(title, due, priority string) {
			one(service().Add(todo.Draft{Title: title, Due: due, Priority: priority}))
		})
	step(sc, `^the user (ticks|unticks|edits|deletes) the task "([^"]+)" in the view$`, func(action, id string) {
		switch action {
		case "ticks":
			one(service().SetDone(id, true))
		case "unticks":
			one(service().SetDone(id, false))
		case "edits":
			title := "Renamed"
			one(service().Update(id, todo.Patch{Title: &title}))
		default:
			view.tasks, view.err = nil, service().Delete(id)
		}
	})
	step(sc, `^the user edits the task "([^"]+)" in the view with:$`, func(id string, table *godog.Table) error {
		var p todo.Patch
		for _, row := range table.Rows {
			v := row.Cells[1].Value
			switch row.Cells[0].Value {
			case "title":
				p.Title = &v
			case "due":
				p.Due = &v
			case "priority":
				p.Priority = &v
			default:
				return fmt.Errorf("unknown field %q", row.Cells[0].Value)
			}
		}
		one(service().Update(id, p))
		return nil
	})

	step(sc, `^the view receives the task ids "([^"]*)"$`, func(ids string) error {
		if view.err != nil {
			return view.err
		}
		got := make([]string, 0, len(view.tasks))
		for _, t := range view.tasks {
			got = append(got, t.ID)
		}
		if strings.Join(got, ", ") != ids {
			return fmt.Errorf("ids %v, want %s", got, ids)
		}
		return nil
	})
	step(sc, `^the view receives the task:$`, func(table *godog.Table) error {
		if view.err != nil {
			return view.err
		}
		want, err := taskRows(table)
		if err != nil {
			return err
		}
		// The task as the interface reads it, across the Wails boundary.
		got, err := roundTrip[[]todo.Task](view.tasks)
		if err != nil {
			return err
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("tasks %+v, want %+v", got, want)
		}
		return nil
	})
	step(sc, `^the view is refused with the error code "([^"]+)"$`, func(code string) error {
		if view.err == nil {
			return errors.New("the call was not refused")
		}
		var sent wails.ErrorPayload
		if err := json.Unmarshal(wails.MarshalError(view.err), &sent); err != nil {
			return err
		}
		if string(sent.Code) != code {
			return fmt.Errorf("error code %q, want %q: %w", sent.Code, code, view.err)
		}
		return nil
	})
	step(sc, `^the interface is notified of (\d+) task changes?$`, func(n int) error {
		if got := world().changes; got != n {
			return fmt.Errorf("%d change notifications, want %d", got, n)
		}
		return nil
	})
}
