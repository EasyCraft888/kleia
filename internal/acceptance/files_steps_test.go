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
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
	"github.com/easycraft/kleia/internal/registry"
)

// filesWorld drives the files module through the agent loop: a scripted
// model calls the tool, the real Command, fsguard and file system answer.
type filesWorld struct {
	root     string // temporary root, resolved (no symbolic link)
	docs     string // the allowed folder "Documents"
	outside  string // a folder outside the allowed ones
	app      appdirs.Dirs
	settings ports.Settings
	llm      *llmtest.LLM
	conv     ports.Conversation
	finished []agent.ToolCallFinished
}

func newFilesWorld() (*filesWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-files-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	w := &filesWorld{
		root:    root,
		docs:    filepath.Join(root, "Documents"),
		outside: filepath.Join(root, "outside"),
		app:     appdirs.In(filepath.Join(root, "Application Support", appdirs.Name)),
	}
	for _, dir := range []string{w.docs, w.outside} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

// call has the model call a files tool once, then answer.
func (w *filesWorld) call(name string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	w.llm = llmtest.New(llmtest.Calls("", llmtest.Call("t1", name, string(raw))), llmtest.Text("Done."))
	core, err := command.NewCore(command.Deps{
		Policy:   mustPolicy(nil),
		Approver: &commandtest.Approver{Log: &commandtest.Log{}},
		Journal:  &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	tools := registry.New()
	for _, h := range files.Handlers(files.Deps{
		Settings:   func() ports.Settings { return w.settings },
		Protected:  w.app.Protected(),
		Downloaded: files.DownloadDetector(filepath.Join(w.docs, "Downloads")),
	}) {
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
	w.conv = ports.Conversation{ID: "files"}
	return a.Send(context.Background(), &w.conv, "Look at my files")
}

// result is what the model received for its tool call.
func (w *filesWorld) result() (ports.ToolResultPart, error) {
	reqs := w.llm.Requests()
	if len(reqs) < 2 {
		return ports.ToolResultPart{}, fmt.Errorf("the model was called %d times", len(reqs))
	}
	for _, m := range reqs[len(reqs)-1].Messages {
		for _, part := range m.Parts {
			if r, ok := part.(ports.ToolResultPart); ok && r.CallID == "t1" {
				return r, nil
			}
		}
	}
	return ports.ToolResultPart{}, errors.New("no tool result")
}

func (w *filesWorld) success() (string, error) {
	r, err := w.result()
	if err != nil {
		return "", err
	}
	if r.IsError {
		return "", fmt.Errorf("the call failed: %s", r.Content)
	}
	return r.Content, nil
}

func initFiles(sc *godog.ScenarioContext) {
	var w *filesWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newFilesWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if w != nil {
			_ = os.RemoveAll(w.root)
		}
		return ctx, err
	})

	sc.Step(`^the user allowed the folder "Documents"$`, func() {
		w.settings.AllowedFolders = []string{w.docs}
	})
	sc.Step(`^the user removes every allowed folder$`, func() {
		w.settings.AllowedFolders = nil
	})
	sc.Step(`^"Documents" contains the file "([^"]+)" with "([^"]*)"$`, func(rel, content string) error {
		return writeFile(filepath.Join(w.docs, rel), content)
	})
	sc.Step(`^"Documents" contains the downloaded file "(Downloads/[^"]+)" with "([^"]*)"$`, func(rel, content string) error {
		return writeFile(filepath.Join(w.docs, rel), content)
	})
	sc.Step(`^a file "([^"]+)" outside the allowed folders$`, func(name string) error {
		return writeFile(filepath.Join(w.outside, name), "secret")
	})
	sc.Step(`^the application's folders lie inside "Documents", with a configuration mentioning "([^"]+)"$`,
		func(word string) error {
			w.app = appdirs.In(filepath.Join(w.docs, appdirs.Name))
			if err := writeFile(w.app.ConfigFile(), "# "+word+" limit\n"); err != nil {
				return err
			}
			return writeFile(filepath.Join(w.app.Journal, "journal.log"), word)
		})
	sc.Step(`^"Documents" contains a link "([^"]+)" to a folder outside the allowed folders holding a "([^"]+)" that mentions "([^"]+)"$`,
		func(link, name, word string) error {
			if err := writeFile(filepath.Join(w.outside, name), word); err != nil {
				return err
			}
			return symlink(w.outside, filepath.Join(w.docs, link))
		})
	sc.Step(`^"Documents" contains a link "([^"]+)" to the file outside the allowed folders$`, func(link string) error {
		return symlink(filepath.Join(w.outside, "secret.txt"), filepath.Join(w.docs, link))
	})

	sc.Step(`^the model searches the files named "([^"]+)"$`, func(name string) error {
		return w.call(files.SearchName, map[string]any{"name": name})
	})
	sc.Step(`^the model searches the files containing "([^"]+)"$`, func(text string) error {
		return w.call(files.SearchName, map[string]any{"content": text})
	})
	sc.Step(`^the model reads "([^"]+)"$`, func(path string) error {
		path = strings.ReplaceAll(path, "{outside}", w.outside)
		return w.call(files.ReadName, map[string]any{"path": path})
	})

	sc.Step(`^the model receives the match "([^"]+)"$`, func(rel string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if !hasLine(text, filepath.Join(w.docs, rel)) {
			return fmt.Errorf("no match %s in:\n%s", rel, text)
		}
		return nil
	})
	sc.Step(`^the model does not receive the match "([^"]+)"$`, func(rel string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, filepath.Join(w.docs, rel)) {
			return fmt.Errorf("unexpected match %s in:\n%s", rel, text)
		}
		return nil
	})
	sc.Step(`^the model receives the match "([^"]+)" at line (\d+) with "([^"]+)"$`, func(rel string, line int, snippet string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		want := fmt.Sprintf("%s:%d: %s", filepath.Join(w.docs, rel), line, snippet)
		if !hasLine(text, want) {
			return fmt.Errorf("no line %q in:\n%s", want, text)
		}
		return nil
	})
	sc.Step(`^no match comes from the application's folders$`, func() error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, w.app.Config) {
			return fmt.Errorf("a protected file was found:\n%s", text)
		}
		return nil
	})
	sc.Step(`^no match comes from outside the allowed folders$`, func() error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, w.outside) || strings.Contains(text, "budget.txt") {
			return fmt.Errorf("a file outside the allowed folders was found:\n%s", text)
		}
		return nil
	})
	sc.Step(`^the model receives the content "([^"]*)"$`, func(want string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if text != want {
			return fmt.Errorf("content %q, want %q", text, want)
		}
		return nil
	})
	sc.Step(`^the call to "([^"]+)" fails because "([^"]+)"$`, func(name, reason string) error {
		for _, f := range w.finished {
			if f.Name != name {
				continue
			}
			if f.Status != command.StatusFailed || !strings.Contains(f.Result, reason) {
				return fmt.Errorf("status %s, result %q, want the reason %q", f.Status, f.Result, reason)
			}
			r, err := w.result()
			if err != nil {
				return err
			}
			if !r.IsError || !strings.Contains(r.Content, reason) {
				return fmt.Errorf("the model received %+v", r)
			}
			return nil
		}
		return fmt.Errorf("%s was not called", name)
	})
	sc.Step(`^the conversation (stays untainted|becomes tainted)$`, func(state string) error {
		if w.conv.Contaminated != (state == "becomes tainted") {
			return fmt.Errorf("contaminated: %v", w.conv.Contaminated)
		}
		return nil
	})
	sc.Step(`^the result of "([^"]+)" is external in the history$`, func(name string) error {
		for i, m := range w.conv.Messages {
			for _, p := range m.Parts {
				call, ok := p.(ports.ToolCallPart)
				if !ok || call.Name != name || i+1 >= len(w.conv.Messages) {
					continue
				}
				next := w.conv.Messages[i+1]
				if next.Origin != ports.OriginExternal {
					return fmt.Errorf("result of origin %q", next.Origin)
				}
				return nil
			}
		}
		return fmt.Errorf("no call to %s in the history", name)
	})
}

// symlink skips the scenario where links cannot be created (Windows without
// the privilege).
func symlink(target, link string) error {
	if err := os.Symlink(target, link); err != nil {
		return godog.ErrSkip
	}
	return nil
}

func hasLine(text, want string) bool {
	for _, line := range strings.Split(text, "\n") {
		if line == want || strings.HasPrefix(line, want+" ") {
			return true
		}
	}
	return false
}
