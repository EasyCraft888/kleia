package main

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/appdirs"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/builtin"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/ports"
)

// cliProfiles are the programs the CLI runner knows (E13, ADR 0053): each
// is a built-in module, disabled until the user enables it.
func cliProfiles() []cli.Profile {
	return []cli.Profile{gh.Profile()}
}

// newCLIDeps is the runner of the CLI tools: programs found once, run
// without a shell, in the allowed folders of the current settings.
func newCLIDeps(settings func() ports.Settings, dirs appdirs.Dirs) (cli.Deps, *execrun.Locator) {
	locator := execrun.NewLocator(nil)
	return cli.Deps{Runner: execrun.New(), Locator: locator, Settings: settings, Protected: dirs.Protected()}, locator
}

// cliModules wraps the tools of every profile.
func cliModules(core *command.Core, d cli.Deps) ([]builtin.Module, error) {
	var out []builtin.Module
	for _, p := range cliProfiles() {
		cmds, err := wrapAll(core, cli.Handlers(p, d))
		if err != nil {
			return nil, err
		}
		out = append(out, builtin.Module{Manifest: cli.Manifest(p), Commands: cmds})
	}
	return out, nil
}

// cliDefaults are the levels of the profiles' tools: a read runs on its
// own, a write or a destructive call asks.
func cliDefaults() []ports.PermissionRule {
	var out []ports.PermissionRule
	for _, p := range cliProfiles() {
		out = append(out, cli.Defaults(p)...)
	}
	return out
}
