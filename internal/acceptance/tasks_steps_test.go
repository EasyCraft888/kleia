package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/todo"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// tasksWorld drives the tasks module through the agent loop: a scripted
// model calls the tool, the real Command and the real task file answer.
type tasksWorld struct {
	root     string
	app      appdirs.Dirs
	tainted  bool // the conversation starts tainted
	refuse   bool // the user refuses every validation
	approver *commandtest.Approver
	llm      *llmtest.LLM
	finished []agent.ToolCallFinished
	store    *todo.Store // shared by the tools and the tasks view
	changes  int         // change notifications of the store
}

func newTasksWorld() (*tasksWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-tasks-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	return &tasksWorld{root: root, app: appdirs.In(filepath.Join(root, appdirs.Name))}, nil
}

// file is the task file, as the composition root places it.
func (w *tasksWorld) file() string {
	return filepath.Join(w.app.Data, todo.FileName)
}

// taskStore is the store of the task file, shared by the tools and the
// service of the view, as the composition root shares it.
func (w *tasksWorld) taskStore() *todo.Store {
	if w.store == nil {
		w.store = todo.NewStore(todo.Deps{Path: w.file(), Changed: func() { w.changes++ }})
	}
	return w.store
}

// call has the model call a tasks tool once, then answer.
func (w *tasksWorld) call(name string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	w.llm = llmtest.New(llmtest.Calls("", llmtest.Call("t1", name, string(raw))), llmtest.Text("Done."))
	rules, err := policy.WithDefaults(nil, todo.Defaults()...)
	if err != nil {
		return err
	}
	w.approver = &commandtest.Approver{Log: &commandtest.Log{}}
	if w.refuse {
		w.approver.Decide = func(context.Context, ports.ApprovalRequest) (ports.Decision, error) {
			return ports.Decision{Verdict: ports.VerdictRejected}, nil
		}
	}
	core, err := command.NewCore(command.Deps{
		Policy:   rules,
		Approver: w.approver,
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, h := range w.taskStore().Handlers() {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(w.llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	conv := ports.Conversation{ID: "tasks", Contaminated: w.tainted}
	return a.Send(context.Background(), &conv, "Look at my tasks")
}

// last is the end of the single tool call of the scenario.
func (w *tasksWorld) last() (agent.ToolCallFinished, error) {
	if len(w.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(w.finished))
	}
	return w.finished[0], nil
}

// tasks is the structured result of the call: one task, or the list.
func (w *tasksWorld) tasks() ([]todo.Task, error) {
	f, err := w.last()
	if err != nil {
		return nil, err
	}
	if f.Status != command.StatusSuccess {
		return nil, fmt.Errorf("status %s: %s", f.Status, f.Result)
	}
	var list todo.ListResult
	if err := json.Unmarshal(f.Data, &list); err == nil && list.Tasks != nil {
		return list.Tasks, nil
	}
	var one todo.Task
	if err := json.Unmarshal(f.Data, &one); err != nil {
		return nil, fmt.Errorf("data %s: %w", f.Data, err)
	}
	return []todo.Task{one}, nil
}

func (w *tasksWorld) readFile() (string, error) {
	data, err := os.ReadFile(w.file())
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (w *tasksWorld) writeFile(content string) error {
	if err := os.MkdirAll(w.app.Data, 0o700); err != nil {
		return err
	}
	return os.WriteFile(w.file(), []byte(content), 0o600)
}

// taskRows turns a table | id | title | done | due | priority | into tasks.
func taskRows(table *godog.Table) ([]todo.Task, error) {
	var out []todo.Task
	for i, row := range table.Rows {
		if i == 0 {
			continue
		}
		if len(row.Cells) != 5 {
			return nil, fmt.Errorf("row %d: %d cells, want 5", i, len(row.Cells))
		}
		c := func(n int) string { return row.Cells[n].Value }
		out = append(out, todo.Task{ID: c(0), Title: c(1), Done: c(2) == "yes", Due: c(3), Priority: c(4)})
	}
	return out, nil
}

func initTasks(sc *godog.ScenarioContext) {
	var w *tasksWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newTasksWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			_ = os.RemoveAll(w.root)
		}
		return ctx, nil
	})

	initTasksView(sc, func() *tasksWorld { return w })
	step(sc, `^the task file contains:$`, func(doc *godog.DocString) error {
		return w.writeFile(doc.Content + "\n")
	})
	step(sc, `^the user ticks "([^"]+)" by hand in the task file$`, func(title string) error {
		content, err := w.readFile()
		if err != nil {
			return err
		}
		ticked := strings.Replace(content, "- [ ] "+title, "- [x] "+title, 1)
		if ticked == content {
			return fmt.Errorf("no open task %q in:\n%s", title, content)
		}
		return w.writeFile(ticked)
	})
	step(sc, `^the user adds the line "([^"]+)" by hand in the task file$`, func(line string) error {
		content, err := w.readFile()
		if err != nil {
			return err
		}
		return w.writeFile(content + line + "\n")
	})
	step(sc, `^the task conversation already contains external content$`, func() {
		w.tainted = true
	})
	step(sc, `^the user refuses the validation of the task tool$`, func() {
		w.refuse = true
	})

	step(sc, `^the model adds the task "([^"]+)"$`, func(title string) error {
		return w.call(todo.AddName, map[string]any{"title": title})
	})
	step(sc, `^the model adds the task "([^"]+)" due "([^"]+)" with priority "([^"]+)"$`, func(title, due, priority string) error {
		return w.call(todo.AddName, map[string]any{"title": title, "due": due, "priority": priority})
	})
	step(sc, `^the model lists the tasks$`, func() error {
		return w.call(todo.ListName, map[string]any{})
	})
	step(sc, `^the model lists (?:the )?(open|done|all) (?:the )?tasks$`, func(status string) error {
		return w.call(todo.ListName, map[string]any{"status": status})
	})
	step(sc, `^the model updates the task "([^"]+)" with:$`, func(id string, table *godog.Table) error {
		args := map[string]any{"id": id}
		for _, row := range table.Rows {
			args[row.Cells[0].Value] = row.Cells[1].Value
		}
		return w.call(todo.UpdateName, args)
	})
	step(sc, `^the model (completes|reopens|deletes|renames) the task "([^"]+)"$`, func(action, id string) error {
		switch action {
		case "completes":
			return w.call(todo.CompleteName, map[string]any{"id": id})
		case "reopens":
			return w.call(todo.CompleteName, map[string]any{"id": id, "done": false})
		case "deletes":
			return w.call(todo.DeleteName, map[string]any{"id": id})
		default:
			return w.call(todo.UpdateName, map[string]any{"id": id, "title": "Renamed"})
		}
	})

	step(sc, `^the task call succeeds without asking the user$`, func() error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusSuccess {
			return fmt.Errorf("status %s: %s", f.Status, f.Result)
		}
		if reqs := w.approver.Requests(); len(reqs) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", reqs[0].Tool)
		}
		return nil
	})
	step(sc, `^the task call is rejected$`, func() error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusRejected {
			return fmt.Errorf("status %s, want %s", f.Status, command.StatusRejected)
		}
		return nil
	})
	step(sc, `^the task call fails because "([^"]+)"$`, func(reason string) error {
		f, err := w.last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusFailed || !strings.Contains(f.Result, reason) {
			return fmt.Errorf("status %s, result %q, want the reason %q", f.Status, f.Result, reason)
		}
		return nil
	})
	step(sc, `^the task result is:$`, func(table *godog.Table) error {
		want, err := taskRows(table)
		if err != nil {
			return err
		}
		got, err := w.tasks()
		if err != nil {
			return err
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("tasks %+v, want %+v", got, want)
		}
		return nil
	})
	step(sc, `^the model receives the task ids "([^"]*)"$`, func(ids string) error {
		got, err := w.tasks()
		if err != nil {
			return err
		}
		var list []string
		for _, t := range got {
			list = append(list, t.ID)
		}
		if strings.Join(list, ", ") != ids {
			return fmt.Errorf("ids %v, want %s", list, ids)
		}
		return nil
	})
	step(sc, `^the task file reads:$`, func(doc *godog.DocString) error {
		got, err := w.readFile()
		if err != nil {
			return err
		}
		if want := doc.Content + "\n"; got != want {
			return fmt.Errorf("the task file reads:\n%s\nwant:\n%s", got, want)
		}
		return nil
	})
	step(sc, `^the task file is still missing$`, func() error {
		if _, err := os.Stat(w.file()); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the task file exists (%w)", err)
		}
		return nil
	})
	step(sc, `^the data folder holds only the task file$`, func() error {
		entries, err := os.ReadDir(w.app.Data)
		if err != nil {
			return err
		}
		if len(entries) != 1 || entries[0].Name() != todo.FileName {
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			return fmt.Errorf("the data folder holds %v", names)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm the task tool "([^"]+)" because the conversation is tainted$`, func(name string) error {
		reqs := w.approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != name || reqs[0].Reason != ports.ReasonContaminated {
			return fmt.Errorf("validations asked: %+v", reqs)
		}
		return nil
	})
}
