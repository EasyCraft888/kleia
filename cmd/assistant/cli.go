package main

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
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

// cliModules wraps the tools of every profile, one module per profile.
func cliModules(core *command.Core, deps cli.Deps, profiles []cli.Profile) ([]builtin.Module, error) {
	modules := make([]builtin.Module, 0, len(profiles))
	for _, profile := range profiles {
		commands, err := wrapAll(core, cli.Handlers(profile, deps))
		if err != nil {
			return nil, err
		}
		modules = append(modules, builtin.Module{Manifest: cli.Manifest(profile), Commands: commands})
	}
	return modules, nil
}

// cliDefaults are the levels of the profiles' tools: a read runs on its
// own, a write or a destructive call asks.
func cliDefaults(profiles []cli.Profile) []ports.PermissionRule {
	var rules []ports.PermissionRule
	for _, profile := range profiles {
		rules = append(rules, cli.Defaults(profile)...)
	}
	return rules
}
