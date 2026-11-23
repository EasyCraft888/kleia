package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/skillfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// skillsWorld drives the skill store through its port, on a real skills
// folder of a temporary data folder.
type skillsWorld struct {
	root  string
	app   appdirs.Dirs
	store *skillfs.Store
	err   error // outcome of the last store call

	agent         skillsAgent // the agent side (E18-3 and later)
	imports       importWorld // the import side (E18-7)
	skillsService *wails.SkillsService
	extraTools    []command.Handler // other tools of the registry
}

func newSkillsWorld() (*skillsWorld, error) {
	tmp, err := os.MkdirTemp("", "kleia-skills-")
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return nil, err
	}
	w := &skillsWorld{root: root, app: appdirs.In(filepath.Join(root, appdirs.Name))}
	w.restart()
	return w, nil
}

// dir is the skills folder, as the composition root places it.
func (w *skillsWorld) dir() string { return filepath.Join(w.app.Data, skillfs.FolderName) }

func (w *skillsWorld) restart() { w.store = skillfs.New(skillfs.Deps{Dir: w.dir()}) }

// manifest is a minimal SKILL.md for a name.
func manifest(name string) string {
	return "---\nname: " + name + "\ndescription: A skill.\n---\nDo the task.\n"
}

func (w *skillsWorld) create(files []ports.SkillFile) {
	_, w.err = w.store.Create(context.Background(), ports.NewSkill{Files: files, Origin: ports.SkillCreated, Enabled: true})
}

// tableFiles reads a path | content table.
func tableFiles(table *godog.Table) []ports.SkillFile {
	var files []ports.SkillFile
	for i, row := range table.Rows {
		if i == 0 {
			continue
		}
		files = append(files, ports.SkillFile{
			Path:    strings.TrimSpace(row.Cells[0].Value),
			Content: []byte(strings.TrimSpace(row.Cells[1].Value) + "\n"),
		})
	}
	return files
}

// codeIs checks that err carries the code and exactly the parameters
// "k=v, k=v" (any order).
func codeIs(err error, code, params string) error {
	var coded *errcode.Error
	if !errors.As(err, &coded) {
		return fmt.Errorf("want the code %s, got %w", code, err)
	}
	if string(coded.Code) != code {
		return fmt.Errorf("code %s, want %s", coded.Code, code)
	}
	var got []string
	for k, v := range coded.Params {
		got = append(got, k+"="+v)
	}
	sort.Strings(got)
	var want []string
	for _, p := range strings.Split(params, ",") {
		if p = strings.TrimSpace(p); p != "" {
			want = append(want, p)
		}
	}
	sort.Strings(want)
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		return fmt.Errorf("parameters %v, want %v", got, want)
	}
	return nil
}

func initSkillsStore(sc *godog.ScenarioContext) {
	var w *skillsWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		var err error
		w, err = newSkillsWorld()
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if w != nil {
			if w.agent.manager != nil {
				w.agent.manager.Cancel(skillsConversation)
			}
			if w.agent.store != nil {
				_ = w.agent.store.Close()
			}
			_ = os.RemoveAll(w.root)
		}
		return ctx, nil
	})
	world := func() *skillsWorld { return w }
	initSkillsStoreWhen(sc, world)
	initSkillsStoreThen(sc, world)
	initSkillsAgent(sc, world)
	initSkillsSecurity(sc, world)
	initSkillsEditor(sc, world)
	initSkillsImport(sc, world)
	initSkillsInvoke(sc, world)
	initSkillsBudget(sc, world)
}

func initSkillsStoreWhen(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the user creates the skill:$`, func(doc *godog.DocString) {
		world().create([]ports.SkillFile{{Path: "SKILL.md", Content: []byte(doc.Content + "\n")}})
	})
	step(sc, `^the user creates the skill "([^"]+)" with the files:$`, func(name string, table *godog.Table) {
		files := append([]ports.SkillFile{{Path: "SKILL.md", Content: []byte(manifest(name))}}, tableFiles(table)...)
		world().create(files)
	})
	step(sc, `^the user creates a skill from the files:$`, func(table *godog.Table) {
		world().create(tableFiles(table))
	})
	step(sc, `^the user creates the skill "([^"]+)" with instructions of (\d+) characters$`, func(name string, n int) {
		body := "---\nname: " + name + "\ndescription: Big.\n---\n" + strings.Repeat("x", n) + "\n"
		world().create([]ports.SkillFile{{Path: "SKILL.md", Content: []byte(body)}})
	})
	step(sc, `^the user created the skill "([^"]+)"$`, func(name string) error {
		w := world()
		w.create([]ports.SkillFile{{Path: "SKILL.md", Content: []byte(manifest(name))}})
		return w.err
	})
	step(sc, `^the user (enables|disables) the skill "([^"]+)"$`, func(verb, name string) {
		w := world()
		w.err = w.store.SetEnabled(context.Background(), name, verb == "enables")
	})
	step(sc, `^Kleia restarts$`, func() { world().restart() })
	step(sc, `^the user copies by hand the skill folder "([^"]+)" with:$`, func(name string, doc *godog.DocString) error {
		dir := filepath.Join(world().dir(), name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(doc.Content+"\n"), 0o600)
	})
	step(sc, `^the user replaces the skill "([^"]+)" with:$`, func(name string, doc *godog.DocString) {
		w := world()
		_, w.err = w.store.Update(context.Background(), name, []ports.SkillFile{{Path: "SKILL.md", Content: []byte(doc.Content + "\n")}})
	})
	step(sc, `^the user deletes the skill "([^"]+)"$`, func(name string) {
		w := world()
		w.err = w.store.Delete(context.Background(), name)
	})
}

func initSkillsStoreThen(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the skill store succeeds$`, func() error { return world().err })
	step(sc, `^the skill store refuses with "([^"]*)" and the parameters "([^"]*)"$`, func(code, params string) error {
		return codeIs(world().err, code, params)
	})
	step(sc, `^the skills are:$`, func(table *godog.Table) error {
		list, err := world().store.List(context.Background())
		if err != nil {
			return err
		}
		return skillsMatch(list, table)
	})
	step(sc, `^the skill file "([^"]+)" starts with "([^"]*)"$`, func(path, prefix string) error {
		b, err := os.ReadFile(filepath.Join(world().dir(), filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		if want := strings.ReplaceAll(prefix, `\n`, "\n"); !strings.HasPrefix(string(b), want) {
			return fmt.Errorf("%s reads:\n%s", path, b)
		}
		return nil
	})
	step(sc, `^the skill file "([^"]+)" does not contain "([^"]*)"$`, func(path, text string) error {
		b, err := os.ReadFile(filepath.Join(world().dir(), filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		if strings.Contains(string(b), text) {
			return fmt.Errorf("%s contains %q:\n%s", path, text, b)
		}
		return nil
	})
	step(sc, `^the skill "([^"]+)" has the resources "([^"]*)"$`, func(name, paths string) error {
		s, err := world().store.Get(context.Background(), name)
		if err != nil {
			return err
		}
		if got := strings.Join(s.Resources, ", "); got != paths {
			return fmt.Errorf("resources %q, want %q", got, paths)
		}
		return nil
	})
	step(sc, `^the skills folder holds no skill$`, func() error {
		entries, err := os.ReadDir(world().dir())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				return fmt.Errorf("the skills folder holds %s", e.Name())
			}
		}
		return nil
	})
}

// skillsMatch compares a list of skills with a table whose header names the
// columns to check: name, description, version, enabled (yes/no), origin.
func skillsMatch(list []ports.SkillInfo, table *godog.Table) error {
	if len(list) != len(table.Rows)-1 {
		return fmt.Errorf("%d skills, want %d", len(list), len(table.Rows)-1)
	}
	header := table.Rows[0].Cells
	for i, row := range table.Rows[1:] {
		s := list[i]
		for j, cell := range row.Cells {
			want := strings.TrimSpace(cell.Value)
			var got string
			switch col := strings.TrimSpace(header[j].Value); col {
			case "name":
				got = s.Manifest.Name
			case "description":
				got = s.Manifest.Description
			case "version":
				got = s.Manifest.Version
			case "enabled":
				got = map[bool]string{true: "yes", false: "no"}[s.Enabled]
			case "origin":
				got = string(s.Origin)
			case "source":
				got = s.Source
			default:
				return fmt.Errorf("unknown column %q", col)
			}
			if got != want {
				return fmt.Errorf("skill %d, %s: %q, want %q", i+1, header[j].Value, got, want)
			}
		}
	}
	return nil
}
