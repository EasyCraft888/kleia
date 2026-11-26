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
	"github.com/easycraft/kleia/internal/modules/duckdb"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/modules/git"
	"github.com/easycraft/kleia/internal/modules/pandoc"
	"github.com/easycraft/kleia/internal/modules/rclone"
	"github.com/easycraft/kleia/internal/ports"
)

// cliProfiles are the programs the CLI runner knows (E13, ADR 0053): each
// is a built-in module, disabled until the user enables it.
func cliProfiles() []cli.Profile {
	return []cli.Profile{gh.Profile(), git.Profile(), pandoc.Profile(), rclone.Profile()}
}

// newCLIDeps is the runner of the CLI tools: programs found once by the
// locator, run without a shell, in the allowed folders of the current
// settings, never in the protected zones.
func newCLIDeps(settings func() ports.Settings, locator ports.BinaryLocator, protected []string) cli.Deps {
	return cli.Deps{Runner: execrun.New(), Locator: locator, Settings: settings, Protected: protected}
}

// protectedZones are the zones every guard of Kleia refuses to read and to
// write (files, the CLI runner, the bash sandbox, the knowledge indexer,
// the attachments): Kleia's own folders and, when the locator finds rclone
// at start, the rclone.conf rclone reads next to its program (ADR 0075).
// Built once, at start.
func protectedZones(dirs appdirs.Dirs, locator ports.BinaryLocator) []string {
	return append(dirs.Protected(), rclone.StartZones(locator)...)
}

// cliModules wraps the tools of every profile, the bash tool, confined by
// the system's sandbox (E13-3, ADR 0054), and the locked DuckDB query
// (E13-8, ADR 0072).
func cliModules(core *command.Core, d cli.Deps) ([]builtin.Module, error) {
	run, err := core.Wrap(bash.New(bash.Deps{Deps: d, Sandbox: sandbox.New(d.Locator)}))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", bash.RunName, err)
	}
	out := []builtin.Module{{Manifest: bash.Manifest(), Commands: []*command.Command{run}}}
	query, err := wrapAll(core, duckdb.Handlers(duckdb.Deps{Deps: d}))
	if err != nil {
		return nil, err
	}
	out = append(out, builtin.Module{Manifest: duckdb.Manifest(), Commands: query})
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
	out := append(bash.Defaults(), duckdb.Defaults()...)
	for _, p := range cliProfiles() {
		out = append(out, cli.Defaults(p)...)
	}
	return out
}
