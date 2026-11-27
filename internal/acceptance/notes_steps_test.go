package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/agent"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/notes"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// notesClock is the time of every note scenario.
var notesClock = time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)

// counter is a deterministic source of "random" bytes: 0, 1, 2…
type counter struct{ next byte }

func (c *counter) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = c.next
		c.next++
	}
	return len(p), nil
}

// notesWorld drives the notes module through the agent loop: a scripted
// model calls the tool, the real Command and the real notes folder answer.
type notesWorld struct {
	root     string
	app      appdirs.Dirs
	tainted  bool // the conversation starts tainted
	refuse   bool // the user refuses every validation
	approver *commandtest.Approver
	finished []agent.ToolCallFinished
	store    *notesfs.Store
	written  map[string]string // the files the scenario wrote, as written
	changes  int               // change notifications of the module
}

func newNotesWorld() (*notesWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-notes-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	w := &notesWorld{root: root, app: appdirs.In(filepath.Join(root, appdirs.Name)), written: map[string]string{}}
	w.store = notesfs.New(notesfs.Deps{
		Dir:    w.dir(),
		Now:    func() time.Time { return notesClock },
		Random: &counter{},
	})
	return w, nil
}

// dir is the notes folder, as the composition root places it.
func (w *notesWorld) dir() string {
	return filepath.Join(w.app.Data, notesfs.FolderName)
}

func (w *notesWorld) path(name string) string { return filepath.Join(w.dir(), name) }

// call has the model call a notes tool once, then answer.
func (w *notesWorld) call(name string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	llm := llmtest.New(llmtest.Calls("", llmtest.Call("n1", name, string(raw))), llmtest.Text("Done."))
	rules, err := policy.WithDefaults(nil, notes.Defaults()...)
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
	for _, h := range notes.Handlers(notes.Deps{Store: w.store, Changed: func() { w.changes++ }}) {
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		if err := tools.Register(cmd); err != nil {
			return err
		}
	}
	w.finished = nil
	hub := agent.NewHub(func(_ ports.ConversationID, e agent.Event) {
		if f, ok := e.(agent.ToolCallFinished); ok {
			w.finished = append(w.finished, f)
		}
	})
	a, err := agent.New(llm, tools, agent.Config{}, agent.WithHub(hub))
	if err != nil {
		return err
	}
	conv := ports.Conversation{ID: "notes", Contaminated: w.tainted}
	return a.Send(context.Background(), &conv, "Look at my notes")
}

// last is the end of the single tool call of the step.
func (w *notesWorld) last() (agent.ToolCallFinished, error) {
	if len(w.finished) != 1 {
		return agent.ToolCallFinished{}, fmt.Errorf("%d tool calls finished, want 1", len(w.finished))
	}
	return w.finished[0], nil
}

// success is the data of the successful call, decoded into out.
func (w *notesWorld) success(out any) error {
	f, err := w.last()
	if err != nil {
		return err
	}
	if f.Status != command.StatusSuccess {
		return fmt.Errorf("status %s: %s", f.Status, f.Result)
	}
	if err := json.Unmarshal(f.Data, out); err != nil {
		return fmt.Errorf("data %s: %w", f.Data, err)
	}
	return nil
}

func (w *notesWorld) summaries() ([]notes.Summary, error) {
	var list notes.ListResult
	if err := w.success(&list); err != nil {
		return nil, err
	}
	return list.Notes, nil
}

func (w *notesWorld) writeFile(name, content string) error {
	if err := os.MkdirAll(w.dir(), 0o700); err != nil {
		return err
	}
	w.written[name] = content
	if err := os.WriteFile(w.path(name), []byte(content), 0o600); err != nil {
		return err
	}
	// A file written by hand is older than the scenarios' fixed clock: with
	// the real modification time, a write would keep it as its last update
	// once the real date passes the fixed one.
	handWritten := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	return os.Chtimes(w.path(name), handWritten, handWritten)
}

func (w *notesWorld) readFile(name string) (string, error) {
	data, err := os.ReadFile(w.path(name))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// body is what follows the front matter of a note file.
func (w *notesWorld) body(name string) (string, error) {
	content, err := w.readFile(name)
	if err != nil {
		return "", err
	}
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return "", fmt.Errorf("%s has no front matter:\n%s", name, content)
	}
	_, after, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return "", fmt.Errorf("%s has an unclosed front matter:\n%s", name, content)
	}
	return after, nil
}

func sameText(what, got, want string) error {
	if got != want {
		return fmt.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
	}
	return nil
}

func initNotes(sc *godog.ScenarioContext) {
	var w *notesWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newNotesWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			_ = os.RemoveAll(w.root)
		}
		return ctx, nil
	})
	initNotesGiven(sc, func() *notesWorld { return w })
	initNotesWhen(sc, func() *notesWorld { return w })
	initNotesThen(sc, func() *notesWorld { return w })
	initNotesFiles(sc, func() *notesWorld { return w })
	initNotesView(sc, func() *notesWorld { return w })
}

func initNotesGiven(sc *godog.ScenarioContext, world func() *notesWorld) {
	step(sc, `^the note file "([^"]+)" contains:$`, func(name string, doc *godog.DocString) error {
		w := world()
		if err := w.writeFile(name, doc.Content+"\n"); err != nil {
			return err
		}
		// Written by hand before the scenario's clock: a modification time
		// of the real now would come after it once the real date reaches it.
		before := notesClock.Add(-time.Hour)
		return os.Chtimes(w.path(name), before, before)
	})
	step(sc, `^the notes folder contains the notes:$`, func(table *godog.Table) error {
		for i, row := range table.Rows {
			if i == 0 {
				continue
			}
			if len(row.Cells) != 5 {
				return fmt.Errorf("row %d: %d cells, want 5", i, len(row.Cells))
			}
			c := func(n int) string { return strings.TrimSpace(row.Cells[n].Value) }
			content := "---\nid: " + c(1) + "\ntitle: " + c(2) + "\ncreated: 2026-11-01T08:00:00Z\nupdated: " +
				c(3) + "\n---\n" + c(4) + "\n"
			if err := world().writeFile(c(0), content); err != nil {
				return err
			}
		}
		return nil
	})
	step(sc, `^the user replaces "([^"]+)" with "([^"]+)" by hand in the note file "([^"]+)"$`, func(old, repl, name string) error {
		w := world()
		content, err := w.readFile(name)
		if err != nil {
			return err
		}
		edited := strings.Replace(content, old, repl, 1)
		if edited == content {
			return fmt.Errorf("no %q in:\n%s", old, content)
		}
		return w.writeFile(name, edited)
	})
	step(sc, `^the note conversation already contains external content$`, func() {
		world().tainted = true
	})
	step(sc, `^the user refuses the validation of the note tool$`, func() {
		world().refuse = true
	})
}

func initNotesWhen(sc *godog.ScenarioContext, world func() *notesWorld) {
	step(sc, `^the model creates the note "([^"]+)" with the content:$`, func(title string, doc *godog.DocString) error {
		return world().call(notes.CreateName, map[string]any{"title": title, "content": doc.Content + "\n"})
	})
	step(sc, `^the model reads the note "([^"]+)"$`, func(id string) error {
		return world().call(notes.ReadName, map[string]any{"id": id})
	})
	step(sc, `^the model renames the note "([^"]+)" to "([^"]+)"$`, func(id, title string) error {
		return world().call(notes.UpdateName, map[string]any{"id": id, "title": title})
	})
	step(sc, `^the model replaces the content of the note "([^"]+)" with:$`, func(id string, doc *godog.DocString) error {
		return world().call(notes.UpdateName, map[string]any{"id": id, "content": doc.Content + "\n"})
	})
	step(sc, `^the model appends to the note "([^"]+)":$`, func(id string, doc *godog.DocString) error {
		return world().call(notes.UpdateName, map[string]any{"id": id, "append": doc.Content})
	})
	step(sc, `^the model both replaces and appends to the note "([^"]+)"$`, func(id string) error {
		return world().call(notes.UpdateName, map[string]any{"id": id, "content": "- a pond\n", "append": "- a fence"})
	})
	step(sc, `^the model searches the notes for "([^"]+)"$`, func(query string) error {
		return world().call(notes.SearchName, map[string]any{"query": query})
	})
	step(sc, `^the model lists the notes$`, func() error {
		return world().call(notes.ListName, map[string]any{})
	})
	step(sc, `^the model (reads|renames|deletes) the unknown note "([^"]+)"$`, func(action, id string) error {
		switch action {
		case "reads":
			return world().call(notes.ReadName, map[string]any{"id": id})
		case "deletes":
			return world().call(notes.DeleteName, map[string]any{"id": id})
		}
		return world().call(notes.UpdateName, map[string]any{"id": id, "title": "Renamed"})
	})
	step(sc, `^the model deletes the note "([^"]+)"$`, func(id string) error {
		return world().call(notes.DeleteName, map[string]any{"id": id})
	})
	step(sc, `^the model appends "([^"]+)" to the note listed as "([^"]+)"$`, func(text, title string) error {
		w := world()
		list, err := w.store.List(context.Background(), ports.AnyProject)
		if err != nil {
			return err
		}
		for _, n := range list {
			if n.Title == title {
				return w.call(notes.UpdateName, map[string]any{"id": n.ID, "append": text})
			}
		}
		return fmt.Errorf("no note titled %q in %+v", title, list)
	})
}

func initNotesThen(sc *godog.ScenarioContext, world func() *notesWorld) {
	step(sc, `^the note call succeeds without asking the user$`, func() error {
		w := world()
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
	step(sc, `^the note call is (rejected|refused as invalid)$`, func(how string) error {
		f, err := world().last()
		if err != nil {
			return err
		}
		want := command.StatusRejected
		if how != "rejected" {
			want = command.StatusInvalidArgs
		}
		if f.Status != want {
			return fmt.Errorf("status %s (%s), want %s", f.Status, f.Result, want)
		}
		return nil
	})
	step(sc, `^the note call fails because "([^"]+)"$`, func(reason string) error {
		f, err := world().last()
		if err != nil {
			return err
		}
		if f.Status != command.StatusFailed || !strings.Contains(f.Result, reason) {
			return fmt.Errorf("status %s, result %q, want the reason %q", f.Status, f.Result, reason)
		}
		return nil
	})
	step(sc, `^the model receives the note "([^"]+)" titled "([^"]+)"$`, func(id, title string) error {
		w := world()
		var s notes.Summary
		if err := w.success(&s); err != nil {
			return err
		}
		if s.ID != id || s.Title != title {
			return fmt.Errorf("note %+v, want %s %q", s, id, title)
		}
		if w.changes != 1 {
			return fmt.Errorf("%d change notifications, want 1", w.changes)
		}
		return nil
	})
	step(sc, `^the model receives the note "([^"]+)" titled "([^"]+)" with the body:$`, func(id, title string, doc *godog.DocString) error {
		var n notes.Note
		if err := world().success(&n); err != nil {
			return err
		}
		if n.ID != id || n.Title != title {
			return fmt.Errorf("note %s %q, want %s %q", n.ID, n.Title, id, title)
		}
		return sameText("body", n.Body, doc.Content+"\n")
	})
	step(sc, `^the note text given to the model contains "([^"]+)"$`, func(text string) error {
		f, err := world().last()
		if err != nil {
			return err
		}
		if !strings.Contains(f.Result, text) {
			return fmt.Errorf("text %q, want %q in it", f.Result, text)
		}
		return nil
	})
	step(sc, `^the model receives the note hits:$`, func(table *godog.Table) error {
		var res notes.SearchResult
		if err := world().success(&res); err != nil {
			return err
		}
		var got, want []string
		for _, h := range res.Hits {
			got = append(got, h.ID+" | "+h.Title+" | "+h.Snippet)
		}
		for i, row := range table.Rows {
			if i > 0 {
				want = append(want, row.Cells[0].Value+" | "+row.Cells[1].Value+" | "+row.Cells[2].Value)
			}
		}
		return sameText("hits", strings.Join(got, "\n"), strings.Join(want, "\n"))
	})
	step(sc, `^the model receives the note (ids|titles) "([^"]*)"$`, func(what, want string) error {
		list, err := world().summaries()
		if err != nil {
			return err
		}
		var got []string
		for _, s := range list {
			if what == "ids" {
				got = append(got, s.ID)
			} else {
				got = append(got, s.Title)
			}
		}
		return sameText(what, strings.Join(got, ", "), want)
	})
	step(sc, `^the model can read that note with the body:$`, func(doc *godog.DocString) error {
		w := world()
		list, err := w.summaries()
		if err != nil {
			return err
		}
		if len(list) != 1 {
			return fmt.Errorf("%d notes listed, want 1", len(list))
		}
		if err := w.call(notes.ReadName, map[string]any{"id": list[0].ID}); err != nil {
			return err
		}
		var n notes.Note
		if err := w.success(&n); err != nil {
			return err
		}
		return sameText("body", n.Body, doc.Content+"\n")
	})
	step(sc, `^the user is asked to confirm the note tool "([^"]+)"$`, func(name string) error {
		reqs := world().approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != name || reqs[0].Reason != ports.ReasonPolicy {
			return fmt.Errorf("validations asked: %+v", reqs)
		}
		return nil
	})
	step(sc, `^the model receives the deleted note "([^"]+)" titled "([^"]+)"$`, func(id, title string) error {
		var got notes.DeleteResult
		if err := world().success(&got); err != nil {
			return err
		}
		if got.ID != id || got.Title != title {
			return fmt.Errorf("deleted %+v, want %s %q", got, id, title)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm the note tool "([^"]+)" because the conversation is tainted$`, func(name string) error {
		reqs := world().approver.Requests()
		if len(reqs) != 1 || reqs[0].Tool != name || reqs[0].Reason != ports.ReasonContaminated {
			return fmt.Errorf("validations asked: %+v", reqs)
		}
		return nil
	})
}

func initNotesFiles(sc *godog.ScenarioContext, world func() *notesWorld) {
	step(sc, `^the note file "([^"]+)" reads:$`, func(name string, doc *godog.DocString) error {
		got, err := world().readFile(name)
		if err != nil {
			return err
		}
		return sameText("the note file reads", got, doc.Content+"\n")
	})
	step(sc, `^the note file "([^"]+)" is unchanged$`, func(name string) error {
		w := world()
		got, err := w.readFile(name)
		if err != nil {
			return err
		}
		return sameText("the note file reads", got, w.written[name])
	})
	step(sc, `^the note file "([^"]+)" has the body:$`, func(name string, doc *godog.DocString) error {
		got, err := world().body(name)
		if err != nil {
			return err
		}
		return sameText("the body reads", got, doc.Content+"\n")
	})
	step(sc, `^the body of the note file "([^"]+)" reads:$`, func(name string, doc *godog.DocString) error {
		got, err := world().body(name)
		if err != nil {
			return err
		}
		return sameText("the body reads", got, doc.Content+"\n")
	})
	step(sc, `^the note file "([^"]+)" starts with a front matter titled "([^"]+)"$`, func(name, title string) error {
		content, err := world().readFile(name)
		if err != nil {
			return err
		}
		head, _, _ := strings.Cut(content, "\n---\n")
		for _, want := range []string{"---\nid: n", "\ntitle: " + title + "\n", "\ncreated: ", "\nupdated: 2026-11-22T09:30:00Z"} {
			if !strings.Contains(head+"\n", want) {
				return fmt.Errorf("no %q in the front matter of:\n%s", want, content)
			}
		}
		return nil
	})
	step(sc, `^the notes folder holds only "([^"]+)"$`, func(name string) error {
		entries, err := os.ReadDir(world().dir())
		if err != nil {
			return err
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return sameText("the notes folder holds", strings.Join(names, ", "), name)
	})
	step(sc, `^the notes folder is still missing$`, func() error {
		if _, err := os.Stat(world().dir()); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the notes folder exists (%w)", err)
		}
		return nil
	})
}
