package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/cucumber/godog"
)

// rclone steps (E13-11): the fake rclone (clitest's fakecli) answers the
// profile's probe, "rclone listremotes --long", with the remotes written in
// the file rcloneRemotesFile next to it, as the real one prints them from
// the user's rclone configuration. The settings of the module are written
// as JSON, {"remotes": [...]}, the shape of rclone.Config.

// rcloneRemotesFile is the file the fake rclone reads its remotes from.
const rcloneRemotesFile = "rclone-remotes"

// isRcloneProbe tells whether a run of rclone is the profile's probe.
func isRcloneProbe(args []string) bool {
	return slices.Contains(args, "listremotes") && slices.Contains(args, "--long")
}

// rcloneRemotes sets the remotes of the module's settings.
func (w *cliWorld) rcloneRemotes(names []string) error {
	raw, err := json.Marshal(map[string][]string{"remotes": names})
	w.config[rcloneID] = raw
	return err
}

// rcloneRun is the last run of rclone that is not its probe.
func (w *cliWorld) rcloneRun() ([]string, error) {
	calls, err := w.calls("rclone")
	if err != nil {
		return nil, err
	}
	for i := len(calls) - 1; i >= 0; i-- {
		if !isRcloneProbe(calls[i].Args) {
			return calls[i].Args, nil
		}
	}
	return nil, errors.New("rclone ran nothing but its probe")
}

// rcloneGitExcludes are the git excludes a local destination gets, as the
// approval window shows them: on Windows, the 8.3 short names of ".git"
// too.
func rcloneGitExcludes() string {
	out := `"--exclude=.[gG][iI][tT]/**" "--exclude=**/.[gG][iI][tT]/**" "--exclude=.[gG][iI][tT]"`
	if runtime.GOOS == "windows" {
		out += ` "--exclude=[gG][iI][tT]~*" "--exclude=**/[gG][iI][tT]~*" "--exclude=[gG][iI][tT]~*/**" "--exclude=**/[gG][iI][tT]~*/**"`
	}
	return out
}

func rcloneSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	// The home folder a scenario points at the allowed folder (homeEnv, as
	// the configuration zones do), restored after it.
	var home zonesWorld
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, home.restore()
	})
	sc.Step(`^the user's home folder is the allowed folder$`, func() error {
		return with(func(w *cliWorld) error {
			home.env = map[string]*string{}
			for _, name := range homeEnv {
				if old, ok := os.LookupEnv(name); ok {
					home.env[name] = &old
				} else {
					home.env[name] = nil
				}
			}
			for _, name := range homeEnv[:2] {
				if err := os.Setenv(name, w.allowed); err != nil {
					return fmt.Errorf("variable %s: %w", name, err)
				}
			}
			return os.Unsetenv("XDG_CONFIG_HOME")
		})
	})
	sc.Step(`^the allowed folder holds a link "([^"]*)" to the folder outside it$`, func(rel string) error {
		return with(func(w *cliWorld) error {
			link := filepath.Join(w.allowed, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				return err
			}
			return os.Symlink(w.outside, link)
		})
	})
	sc.Step(`^the model reads "([^"]*)" with files\.read$`, func(path string) error {
		return with(func(w *cliWorld) error {
			raw, err := json.Marshal(map[string]string{"path": w.expand(path)})
			if err != nil {
				return err
			}
			return w.run("files.read", raw)
		})
	})
	sc.Step(`^the call fails because the path is in a protected zone$`, func() error {
		return with(func(w *cliWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Status != "failed" || !strings.Contains(f.Result, "protected zone") || strings.Contains(f.Result, "content of") {
				return fmt.Errorf("status %s: %s", f.Status, f.Result)
			}
			return nil
		})
	})
	sc.Step(`^the folder outside the allowed folders is still empty$`, func() error {
		return with(func(w *cliWorld) error {
			entries, err := os.ReadDir(w.outside)
			if err != nil {
				return err
			}
			if len(entries) != 0 {
				return fmt.Errorf("outside holds %v", entries)
			}
			return nil
		})
	})
	sc.Step(`^the folder of the rclone program holds a file "([^"]*)"$`, func(name string) error {
		return with(func(w *cliWorld) error {
			return os.WriteFile(filepath.Join(w.bin, name), []byte("[evil]\ntype = local\n"), 0o600)
		})
	})
	sc.Step(`^Kleia found rclone when it started$`, func() error {
		return with(func(w *cliWorld) error {
			w.protected = append(w.protected, rcloneStartZones(w.deps().Locator)...)
			return nil
		})
	})
	sc.Step(`^rclone knows the remotes:$`, func(table *godog.Table) error {
		return with(func(w *cliWorld) error {
			var b strings.Builder
			for _, row := range table.Rows[1:] {
				fmt.Fprintf(&b, "%-12s %s\n", row.Cells[0].Value+":", row.Cells[1].Value)
			}
			return os.WriteFile(filepath.Join(w.bin, rcloneRemotesFile), []byte(b.String()), 0o600)
		})
	})
	sc.Step(`^Kleia may reach the rclone remotes "([^"]*)"$`, func(list string) error {
		return with(func(w *cliWorld) error {
			var names []string
			for _, n := range strings.Split(list, ",") {
				names = append(names, strings.TrimSpace(n))
			}
			return w.rcloneRemotes(names)
		})
	})
	sc.Step(`^Kleia may reach no rclone remote$`, func() error {
		return with(func(w *cliWorld) error { return w.rcloneRemotes([]string{}) })
	})
	sc.Step(`^the allowed folder holds a protected zone "([^"]*)"$`, func(rel string) error {
		return with(func(w *cliWorld) error {
			zone := filepath.Join(w.allowed, filepath.FromSlash(rel))
			if err := os.MkdirAll(zone, 0o700); err != nil {
				return err
			}
			w.protected = append(w.protected, zone)
			return nil
		})
	})
	sc.Step(`^"rclone" ran only its probe$`, func() error {
		return with(func(w *cliWorld) error {
			calls, err := w.calls("rclone")
			if err != nil {
				return err
			}
			for _, c := range calls {
				if !isRcloneProbe(c.Args) {
					return fmt.Errorf("rclone ran %q", c.Args)
				}
			}
			return nil
		})
	})
	sc.Step(`^rclone listed its remotes before the call$`, func() error {
		return with(func(w *cliWorld) error {
			calls, err := w.calls("rclone")
			if err != nil {
				return err
			}
			if len(calls) < 2 || !isRcloneProbe(calls[len(calls)-2].Args) || isRcloneProbe(calls[len(calls)-1].Args) {
				var runs [][]string
				for _, c := range calls {
					runs = append(runs, c.Args)
				}
				return fmt.Errorf("rclone ran %q: want the probe, then the call", runs)
			}
			return nil
		})
	})
	sc.Step(`^"rclone" ran the subcommand "([^"]*)" on "([^"]*)"$`, func(sub, location string) error {
		return with(func(w *cliWorld) error {
			args, err := w.rcloneRun()
			if err != nil {
				return err
			}
			if len(args) == 0 || args[0] != sub || !slices.Contains(args, w.expand(location)) {
				return fmt.Errorf("rclone ran %q, want %s on %s", args, sub, w.expand(location))
			}
			return nil
		})
	})
	sc.Step(`^"rclone" ran with the option "([^"]*)"$`, func(opt string) error {
		return with(func(w *cliWorld) error {
			args, err := w.rcloneRun()
			if err != nil {
				return err
			}
			if !slices.Contains(args, opt) {
				return fmt.Errorf("rclone ran %q, want %s in it", args, opt)
			}
			return nil
		})
	})
}
