package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cucumber/godog"
)

// homeEnv are the variables the home folder is looked up from: HOME on Unix,
// USERPROFILE on Windows, XDG_CONFIG_HOME for the configuration zones. A
// scenario points them at a folder inside "Documents" and restores them
// after it, so that no test ever reaches the real home folder.
var homeEnv = []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME"}

// zonesWorld is the state of the user's configuration zones (E13-26): the
// home folder of the scenario, the variables to restore, and the content of
// "Documents" right before the model's first action.
type zonesWorld struct {
	home   string
	env    map[string]*string // original values; nil: the variable was unset
	before map[string]string  // relative path → content ("/" for a folder)
}

// initProtectedZones holds the steps of the user's configuration zones; the
// world is the one of initFiles.
func initProtectedZones(sc *godog.ScenarioContext, world func() *filesWorld) {
	var z zonesWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		z = zonesWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, z.restore()
	})
	// The content of "Documents" is captured right before the model acts, so
	// that a refusal can be checked to change nothing.
	sc.StepContext().Before(func(ctx context.Context, st *godog.Step) (context.Context, error) {
		if z.home == "" || z.before != nil || !strings.HasPrefix(st.Text, "the model ") {
			return ctx, nil
		}
		var err error
		z.before, err = tree(world().docs)
		return ctx, err
	})

	step(sc, `^the user's home folder lies inside "Documents"$`, func() error {
		z.home = filepath.Join(world().docs, "home")
		if err := os.MkdirAll(z.home, 0o700); err != nil {
			return err
		}
		z.env = map[string]*string{}
		for _, name := range homeEnv {
			if old, ok := os.LookupEnv(name); ok {
				z.env[name] = &old
			} else {
				z.env[name] = nil
			}
		}
		for _, name := range homeEnv[:2] {
			if err := os.Setenv(name, z.home); err != nil {
				return fmt.Errorf("variable %s: %w", name, err)
			}
		}
		return os.Unsetenv("XDG_CONFIG_HOME")
	})
	step(sc, `^the home folder contains the file "([^"]+)" with "([^"]*)"$`, func(rel, content string) error {
		if z.home == "" {
			return errors.New("no home folder: the Background declares it")
		}
		return writeFile(filepath.Join(z.home, rel), content)
	})

	step(sc, `^no file changed in "Documents"$`, func() error {
		if z.before == nil {
			return errors.New("the model did not act")
		}
		after, err := tree(world().docs)
		if err != nil {
			return err
		}
		if maps.Equal(z.before, after) {
			return nil
		}
		var diff []string
		for _, rel := range slices.Sorted(maps.Keys(after)) {
			if old, ok := z.before[rel]; !ok {
				diff = append(diff, "added "+rel)
			} else if old != after[rel] {
				diff = append(diff, "changed "+rel)
			}
		}
		for _, rel := range slices.Sorted(maps.Keys(z.before)) {
			if _, ok := after[rel]; !ok {
				diff = append(diff, "removed "+rel)
			}
		}
		return fmt.Errorf("Documents changed: %s", strings.Join(diff, ", "))
	})
	step(sc, `^no match comes from the SSH folder$`, func() error {
		text, err := world().success()
		if err != nil {
			return err
		}
		if strings.Contains(text, filepath.Join(z.home, ".ssh")) || strings.Contains(text, "PRIVATE KEY") {
			return fmt.Errorf("a line of the SSH folder reached the model:\n%s", text)
		}
		return nil
	})
}

// restore puts the home variables back as they were before the scenario.
func (z *zonesWorld) restore() error {
	var errs []error
	for name, value := range z.env {
		var err error
		if value == nil {
			err = os.Unsetenv(name)
		} else {
			err = os.Setenv(name, *value)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restoring %s: %w", name, err))
		}
	}
	z.env = nil
	return errors.Join(errs...)
}

// tree is the content of a folder: every file with its content, every folder
// with "/", by path relative to the folder.
func tree(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "/"
			return nil
		}
		data, err := os.ReadFile(path) // #nosec G304 -- test fixture
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	return out, err
}
