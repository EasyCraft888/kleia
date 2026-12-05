package main

import (
	"fmt"

	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/adapters/sandbox"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/bash"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/modules/pandoc"
	"github.com/easycraft/kleia/internal/ports"
)

// cliProfiles are the programs the CLI runner knows (ADR 0099, restating
// ADR 0053): each is a built-in module, disabled until the user enables it.
func cliProfiles() []cli.Profile {
	return []cli.Profile{gh.Profile(), pandoc.Profile()}
}

// newCLIDeps is the runner of the CLI tools: programs found once, run
// without a shell, in the allowed folders of the current settings. The
// locator is also the one the transcription finds ffmpeg with.
func newCLIDeps(settings func() ports.Settings, dirs appdirs.Dirs) (cli.Deps, *execrun.Locator) {
	locator := execrun.NewLocator(nil)
	return cli.Deps{Runner: execrun.New(), Locator: locator, Settings: settings, Protected: dirs.Protected()}, locator
}

// cliModules wraps the bash tool, confined by the system's sandbox (ADR
// 0099, restating ADR 0054), and the tools of every profile, one module per
// profile.
func cliModules(core *command.Core, deps cli.Deps, profiles []cli.Profile) ([]builtin.Module, error) {
	run, err := core.Wrap(bash.New(bash.Deps{Deps: deps, Sandbox: sandbox.New(deps.Locator)}))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", bash.RunName, err)
	}
	modules := make([]builtin.Module, 0, len(profiles)+1)
	modules = append(modules, builtin.Module{Manifest: bash.Manifest(), Commands: []*command.Command{run}})
	for _, profile := range profiles {
		commands, err := wrapAll(core, cli.Handlers(profile, deps))
		if err != nil {
			return nil, err
		}
		modules = append(modules, builtin.Module{Manifest: cli.Manifest(profile), Commands: commands})
	}
	return modules, nil
}

// cliDefaults are the levels of the bash tool, which always asks, and of
// the profiles' tools: a read runs on its own, a write or a destructive
// call asks.
func cliDefaults(profiles []cli.Profile) []ports.PermissionRule {
	rules := bash.Defaults()
	for _, profile := range profiles {
		rules = append(rules, cli.Defaults(profile)...)
	}
	return rules
}
