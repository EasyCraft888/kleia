package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the working folders of a project (E30-5, ADR 0082), on the
// projects' world (projects_world_test.go). The files tools run through
// the real security core, fsguard and file system of a home folder of the
// scenario; a path written "/x" in a step lies in that home.

func init() { registerProjectSteps(initProjectFolders) }

// projectFolders is the state of the working folders' scenarios.
type projectFolders struct {
	home string // the scenario's home folder, resolved
	app  appdirs.Dirs
	// res is the last files call: its result, the error of the call.
	res command.Result
}

var pf *projectFolders

// folders returns the state of the scenario, its home created on first use.
func (w *projectsWorld) folders() (*projectFolders, error) {
	if pf != nil {
		return pf, nil
	}
	home := filepath.Join(w.dir, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(home)
	if err != nil {
		return nil, err
	}
	pf = &projectFolders{home: resolved, app: appdirs.In(filepath.Join(resolved, "Work", "Kleia"))}
	wails.WithProjectFolders(w.service, func() []string { return w.settings.AllowedFolders }, pf.app.Protected(), nil)
	return pf, nil
}

// at is a step's path in the home folder ("/Work/acme"); a path without
// the leading "/" is kept as written (a relative path).
func (f *projectFolders) at(path string) string {
	if !strings.HasPrefix(path, "/") {
		return path
	}
	return filepath.Join(f.home, filepath.FromSlash(path))
}

// back is a path of the home folder written as a step writes it.
func (f *projectFolders) back(path string) string {
	rel, err := filepath.Rel(f.home, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}
	return "/" + filepath.ToSlash(rel)
}

// withFolders runs a step on the world and the folders of the scenario.
func withFolders(fn func(*projectsWorld, *projectFolders) error) error {
	return withProjects(func(w *projectsWorld) error {
		f, err := w.folders()
		if err != nil {
			return err
		}
		return fn(w, f)
	})
}

// someFolders splits `"a"`, `"a" and "b"`, `"a", "b" and "c"` into paths.
func someFolders(list string) []string {
	var out []string
	for _, part := range strings.Split(list, `"`) {
		part = strings.TrimSpace(part)
		if part != "" && part != "and" && part != "," {
			out = append(out, part)
		}
	}
	return out
}

// setFolders saves the working folders of a project as the Folders section
// does.
func (w *projectsWorld) setFolders(ctx context.Context, f *projectFolders, name string, list []string) error {
	id, err := w.projectID(name)
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(list))
	for _, p := range list {
		paths = append(paths, f.at(p))
	}
	_, w.err = w.service.SetFolders(ctx, id, paths)
	return nil
}

// callFiles has the model call a files tool in the scenario's conversation,
// through the security core, with the files module's dependencies as the
// composition root builds them.
func (w *projectsWorld) callFiles(ctx context.Context, f *projectFolders, tool string, args map[string]any) error {
	rules, err := policy.WithDefaults(w.settings.Permissions, files.Defaults()...)
	if err != nil {
		return err
	}
	core, err := command.NewCore(command.Deps{
		Policy: rules, Approver: &commandtest.Approver{Log: &commandtest.Log{}}, Journal: &commandtest.Journal{Log: &commandtest.Log{}},
	})
	if err != nil {
		return err
	}
	deps := files.Deps{
		Settings:  func() ports.Settings { return w.settings },
		Protected: f.app.Protected(),
		Roots:     files.ProjectRoots(func() ports.Settings { return w.settings }, w.resolver),
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	for _, h := range files.Handlers(deps) {
		if h.Spec().Name != tool {
			continue
		}
		cmd, err := core.Wrap(h)
		if err != nil {
			return err
		}
		f.res, err = cmd.Execute(ctx, command.Invocation{Conversation: w.conv}, raw)
		return err
	}
	return fmt.Errorf("no tool %s", tool)
}

func initProjectFolders(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		pf = nil
		return ctx, nil
	})
	initProjectFoldersGiven(sc)
	initProjectFoldersWhen(sc)
	initProjectFoldersThen(sc)
}

func initProjectFoldersGiven(sc *godog.ScenarioContext) {
	step(sc, `^the user allows, for projects, the folders (".+")$`, func(list string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			w.settings.AllowedFolders = nil
			for _, p := range someFolders(list) {
				w.settings.AllowedFolders = append(w.settings.AllowedFolders, f.at(p))
			}
			return nil
		})
	})
	step(sc, `^the user no longer allows, for projects, the folder "([^"]+)"$`, func(path string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			w.settings.AllowedFolders = slices.DeleteFunc(w.settings.AllowedFolders, func(a string) bool { return a == f.at(path) })
			return nil
		})
	})
	step(sc, `^the user's files for projects are:$`, func(t *godog.Table) error {
		return withFolders(func(_ *projectsWorld, f *projectFolders) error {
			for _, row := range t.Rows[1:] {
				if err := writeFile(f.at(row.Cells[0].Value), row.Cells[1].Value); err != nil {
					return err
				}
			}
			return nil
		})
	})
	step(sc, `^the project "([^"]+)" works in the folders (".+")$`, func(ctx context.Context, name, list string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			if err := w.setFolders(ctx, f, name, someFolders(list)); err != nil {
				return err
			}
			return w.err
		})
	})
}

func initProjectFoldersWhen(sc *godog.ScenarioContext) {
	step(sc, `^the user sets the working folders of "([^"]+)" to (".+")$`, func(ctx context.Context, name, list string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			return w.setFolders(ctx, f, name, someFolders(list))
		})
	})
	step(sc, `^the model reads, in the conversation, the file "([^"]+)"$`, func(ctx context.Context, path string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			return w.callFiles(ctx, f, files.ReadName, map[string]any{"path": f.at(path)})
		})
	})
	step(sc, `^the model searches, in the conversation, the files named "([^"]+)"$`, func(ctx context.Context, name string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			return w.callFiles(ctx, f, files.SearchName, map[string]any{"name": name})
		})
	})
}

func initProjectFoldersThen(sc *godog.ScenarioContext) {
	step(sc, `^the working folders of "([^"]+)" are (".+")$`, func(ctx context.Context, name, list string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			id, err := w.projectID(name)
			if err != nil {
				return err
			}
			p, err := w.service.Get(ctx, id)
			if err != nil {
				return err
			}
			got := make([]string, 0, len(p.Folders))
			for _, folder := range p.Folders {
				got = append(got, f.back(folder))
			}
			if want := someFolders(list); !slices.Equal(got, want) {
				return fmt.Errorf("working folders %q, want %q", got, want)
			}
			return nil
		})
	})
	step(sc, `^the refusal names the working folder "([^"]+)"$`, func(path string) error {
		return withFolders(func(w *projectsWorld, f *projectFolders) error {
			coded, ok := errcode.As(w.err)
			if !ok || coded.Params["folder"] != f.at(path) {
				return fmt.Errorf("refusal %w, want it to name %q", w.err, f.at(path))
			}
			return nil
		})
	})
	step(sc, `^the files call returns "([^"]*)"$`, func(want string) error {
		return withFolders(func(_ *projectsWorld, f *projectFolders) error {
			if f.res.Status != command.StatusSuccess || !strings.Contains(f.res.Output.Text, want) {
				return fmt.Errorf("files call %s (%s), want it to return %q", f.res.Status, f.res.Note+f.res.Output.Text, want)
			}
			return nil
		})
	})
	step(sc, `^the files call is refused: (.+)$`, func(reason string) error {
		return withFolders(func(_ *projectsWorld, f *projectFolders) error {
			// The model is told why: the reason of the guard's refusal.
			if f.res.Status != command.StatusFailed || !strings.Contains(f.res.Note, files.ErrRefused.Error()) || !strings.Contains(f.res.Note, reason) {
				return fmt.Errorf("files call %s (%s), want it refused: %s", f.res.Status, f.res.Note, reason)
			}
			return nil
		})
	})
	step(sc, `^the files found are (".+")$`, func(list string) error {
		return withFolders(func(_ *projectsWorld, f *projectFolders) error {
			if f.res.Status != command.StatusSuccess {
				return fmt.Errorf("files call %s: %s", f.res.Status, f.res.Note)
			}
			var matches []files.Match
			if err := json.Unmarshal(f.res.Output.Data, &matches); err != nil {
				return err
			}
			got := make([]string, 0, len(matches))
			for _, m := range matches {
				got = append(got, f.back(m.Path))
			}
			slices.Sort(got)
			if want := someFolders(list); !slices.Equal(got, want) {
				return fmt.Errorf("files found %q, want %q", got, want)
			}
			return nil
		})
	})
}
