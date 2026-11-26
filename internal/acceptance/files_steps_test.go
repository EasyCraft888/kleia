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
	rules    []ports.PermissionRule // the user's rules, before the module's defaults
	refuse   bool                   // the user refuses every validation
	tainted  bool                   // the conversation starts tainted
	approver *commandtest.Approver
	llm      *llmtest.LLM
	conv     ports.Conversation
	// history are the messages of every call of the scenario, in order: one
	// conversation spanning them (E26-7).
	history  []ports.Message
	finished []agent.ToolCallFinished
	// documents, once a scenario sets the document analysis, are its
	// modules and the documents they read (E42-46).
	documents *fileDocuments
	// ripgrep, once a scenario says whether ripgrep is installed, is the
	// folder the module looks for it in (E13-9); "": no program is looked
	// for, Kleia walks the folders itself.
	ripgrep string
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

// deps are the module's dependencies, as the composition root builds them.
func (w *filesWorld) deps() files.Deps {
	d := files.Deps{
		Settings:   func() ports.Settings { return w.settings },
		Protected:  w.app.Protected(),
		Downloaded: files.DownloadDetector(filepath.Join(w.docs, "Downloads")),
	}
	if w.documents != nil {
		withFilesExtractor(&d, w.documents)
	}
	return d
}

// call has the model call a files tool once, then answer.
func (w *filesWorld) call(name string, args map[string]any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	w.llm = llmtest.New(llmtest.Calls("", llmtest.Call("t1", name, string(raw))), llmtest.Text("Done."))
	// The policy of the application: the user's rules plus the module's
	// defaults, as the composition root builds it.
	rules, err := policy.WithDefaults(w.rules, files.Defaults()...)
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
	deps := w.deps()
	if w.ripgrep != "" {
		if err := withRipgrep(&deps, w.ripgrep); err != nil {
			return err
		}
	}
	for _, h := range files.Handlers(deps) {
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
	w.conv = ports.Conversation{ID: "files", Contaminated: w.tainted}
	err = a.Send(context.Background(), &w.conv, "Look at my files")
	w.history = append(w.history, w.conv.Messages...)
	return err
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

// finishedCall is the end of the call to a tool.
func (w *filesWorld) finishedCall(name string) (agent.ToolCallFinished, error) {
	for _, f := range w.finished {
		if f.Name == name {
			return f, nil
		}
	}
	return agent.ToolCallFinished{}, fmt.Errorf("%s was not called", name)
}

func initFiles(sc *godog.ScenarioContext) {
	var w *filesWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newFilesWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			_ = os.RemoveAll(w.root)
		}
		return ctx, nil
	})

	step(sc, `^the user allowed the folder "Documents"$`, func() {
		w.settings.AllowedFolders = []string{w.docs}
	})
	step(sc, `^the user removes every allowed folder$`, func() {
		w.settings.AllowedFolders = nil
	})
	step(sc, `^"Documents" contains the file "([^"]+)" with "([^"]*)"$`, func(rel, content string) error {
		return writeFile(filepath.Join(w.docs, rel), content)
	})
	step(sc, `^"Documents" contains the downloaded file "(Downloads/[^"]+)" with "([^"]*)"$`, func(rel, content string) error {
		return writeFile(filepath.Join(w.docs, rel), content)
	})
	step(sc, `^a file "([^"]+)" outside the allowed folders$`, func(name string) error {
		return writeFile(filepath.Join(w.outside, name), "secret")
	})
	step(sc, `^the application's folders lie inside "Documents", with a configuration mentioning "([^"]+)"$`,
		func(word string) error {
			w.app = appdirs.In(filepath.Join(w.docs, appdirs.Name))
			if err := writeFile(w.app.ConfigFile(), "# "+word+" limit\n"); err != nil {
				return err
			}
			return writeFile(filepath.Join(w.app.Journal, "journal.log"), word)
		})
	step(sc, `^"Documents" contains a link "([^"]+)" to a folder outside the allowed folders holding a "([^"]+)" that mentions "([^"]+)"$`,
		func(link, name, word string) error {
			if err := writeFile(filepath.Join(w.outside, name), word); err != nil {
				return err
			}
			return symlink(w.outside, filepath.Join(w.docs, link))
		})
	step(sc, `^"Documents" contains a link "([^"]+)" to the file outside the allowed folders$`, func(link string) error {
		return symlink(filepath.Join(w.outside, "secret.txt"), filepath.Join(w.docs, link))
	})

	step(sc, `^the model searches the files named "([^"]+)"$`, func(name string) error {
		return w.call(files.SearchName, map[string]any{"name": name})
	})
	step(sc, `^the model searches the files containing "([^"]+)"$`, func(text string) error {
		return w.call(files.SearchName, map[string]any{"content": text})
	})
	step(sc, `^the model reads "([^"]+)"$`, func(path string) error {
		path = strings.ReplaceAll(path, "{outside}", w.outside)
		return w.call(files.ReadName, map[string]any{"path": path})
	})

	step(sc, `^the model receives the match "([^"]+)"$`, func(rel string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if !hasLine(text, filepath.Join(w.docs, rel)) {
			return fmt.Errorf("no match %s in:\n%s", rel, text)
		}
		return nil
	})
	step(sc, `^the model does not receive the match "([^"]+)"$`, func(rel string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, filepath.Join(w.docs, rel)) {
			return fmt.Errorf("unexpected match %s in:\n%s", rel, text)
		}
		return nil
	})
	step(sc, `^the model receives the match "([^"]+)" at line (\d+) with "([^"]+)"$`, func(rel string, line int, snippet string) error {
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
	step(sc, `^no match comes from the application's folders$`, func() error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, w.app.Config) {
			return fmt.Errorf("a protected file was found:\n%s", text)
		}
		return nil
	})
	step(sc, `^no match comes from outside the allowed folders$`, func() error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if strings.Contains(text, w.outside) || strings.Contains(text, "budget.txt") {
			return fmt.Errorf("a file outside the allowed folders was found:\n%s", text)
		}
		return nil
	})
	step(sc, `^the model receives the content "([^"]*)"$`, func(want string) error {
		text, err := w.success()
		if err != nil {
			return err
		}
		if text != want {
			return fmt.Errorf("content %q, want %q", text, want)
		}
		return nil
	})
	step(sc, `^the call to "([^"]+)" fails because "([^"]+)"$`, func(name, reason string) error {
		f, err := w.finishedCall(name)
		if err != nil {
			return err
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
	})
	initFileWrites(sc, func() *filesWorld { return w })
	initFilesView(sc, func() *filesWorld { return w })
	initFileDocuments(sc, func() *filesWorld { return w })
	initConversationFiles(sc, func() *filesWorld { return w })
	initProtectedZones(sc, func() *filesWorld { return w })
	initFilesRipgrep(sc, func() *filesWorld { return w })
	step(sc, `^the conversation (stays untainted|becomes tainted)$`, func(state string) error {
		if w.conv.Contaminated != (state == "becomes tainted") {
			return fmt.Errorf("contaminated: %v", w.conv.Contaminated)
		}
		return nil
	})
	step(sc, `^the result of "([^"]+)" is external in the history$`, func(name string) error {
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

// initFileWrites holds the steps of files.create, files.move and
// files.delete (E8-2); the world is the one of initFiles.
func initFileWrites(sc *godog.ScenarioContext, world func() *filesWorld) {
	outside := func(path string) string {
		return strings.ReplaceAll(path, "{outside}", world().outside)
	}
	step(sc, `^"Documents" contains the empty folder "([^"]+)"$`, func(rel string) error {
		return os.MkdirAll(filepath.Join(world().docs, rel), 0o700)
	})
	step(sc, `^the user refuses every validation$`, func() {
		world().refuse = true
	})
	step(sc, `^the user set "([^"]+)" to "([^"]+)"$`, func(pattern, level string) {
		w := world()
		w.rules = append(w.rules, ports.PermissionRule{Pattern: pattern, Level: ports.PermissionLevel(level)})
	})
	step(sc, `^the conversation already contains external content$`, func() {
		world().tainted = true
	})

	step(sc, `^the model (creates|overwrites) the file "([^"]+)" with "([^"]*)"$`, func(verb, path, content string) error {
		args := map[string]any{"path": outside(path), "content": content}
		if verb == "overwrites" {
			args["overwrite"] = true
		}
		return world().call(files.CreateName, args)
	})
	step(sc, `^the model moves "([^"]+)" to "([^"]+)"$`, func(from, to string) error {
		return world().call(files.MoveName, map[string]any{"from": outside(from), "to": outside(to)})
	})
	step(sc, `^the model deletes ("[^"]+"(?: and "[^"]+")*)$`, func(list string) error {
		var paths []string
		for _, p := range quotedList(list) {
			paths = append(paths, outside(p))
		}
		return world().call(files.DeleteName, map[string]any{"paths": paths})
	})

	step(sc, `^the call to "(files\.[^"]+)" (succeeds|is rejected)$`, func(name, outcome string) error {
		f, err := world().finishedCall(name)
		if err != nil {
			return err
		}
		want := command.StatusSuccess
		if outcome == "is rejected" {
			want = command.StatusRejected
		}
		if f.Status != want {
			return fmt.Errorf("status %s (%s), want %s", f.Status, f.Result, want)
		}
		return nil
	})
	step(sc, `^the file "([^"]+)" in "Documents" reads "([^"]*)"$`, func(rel, want string) error {
		data, err := os.ReadFile(filepath.Join(world().docs, rel)) // #nosec G304 -- test fixture
		if err != nil {
			return err
		}
		if string(data) != want {
			return fmt.Errorf("%s reads %q, want %q", rel, data, want)
		}
		return nil
	})
	step(sc, `^"Documents" no longer contains "([^"]+)"$`, func(rel string) error {
		if _, err := os.Lstat(filepath.Join(world().docs, rel)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is still there (%w)", rel, err)
		}
		return nil
	})
	step(sc, `^the file "secret.txt" outside the allowed folders and the application's configuration are untouched$`, func() error {
		w := world()
		if data, err := os.ReadFile(filepath.Join(w.outside, "secret.txt")); err != nil || string(data) != "secret" {
			return fmt.Errorf("secret.txt: %q, %w", data, err)
		}
		if data, err := os.ReadFile(w.app.ConfigFile()); err != nil || !strings.Contains(string(data), "budget") {
			return fmt.Errorf("configuration: %q, %w", data, err)
		}
		return nil
	})

	step(sc, `^the user is not asked to confirm anything$`, func() error {
		if reqs := world().approver.Requests(); len(reqs) > 0 {
			return fmt.Errorf("the user was asked to confirm %s", reqs[0].Tool)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm "([^"]+)" of ("[^"]+"(?: and "[^"]+")*)$`, func(name, list string) error {
		req, err := world().request(name, ports.ReasonPolicy)
		if err != nil {
			return err
		}
		var args struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal(req.Args, &args); err != nil {
			return err
		}
		if want := quotedList(list); strings.Join(args.Paths, "|") != strings.Join(want, "|") {
			return fmt.Errorf("asked to delete %v, want %v", args.Paths, want)
		}
		if req.View != files.DeleteView {
			return fmt.Errorf("view %q, want %q", req.View, files.DeleteView)
		}
		return nil
	})
	step(sc, `^the user is asked to confirm "([^"]+)" because the conversation contains external content$`, func(name string) error {
		_, err := world().request(name, ports.ReasonContaminated)
		return err
	})
}

// request is the single validation the user was asked for, of a tool and for
// a reason.
func (w *filesWorld) request(name string, reason ports.ApprovalReason) (ports.ApprovalRequest, error) {
	reqs := w.approver.Requests()
	if len(reqs) != 1 {
		return ports.ApprovalRequest{}, fmt.Errorf("%d validations asked, want 1", len(reqs))
	}
	if reqs[0].Tool != name || reqs[0].Reason != reason {
		return ports.ApprovalRequest{}, fmt.Errorf("asked to confirm %s for %q, want %s for %q", reqs[0].Tool, reqs[0].Reason, name, reason)
	}
	return reqs[0], nil
}

// quotedList returns the quoted strings of `"a" and "b"`.
func quotedList(list string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(list, -1) {
		out = append(out, m[1])
	}
	return out
}
