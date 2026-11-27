package acceptance_test

import (
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/duckdb"
	"github.com/easycraft/kleia/internal/ports"
)

// E13-8 seam: the only place the steps reach what E13-8 creates — the
// duckdb module (internal/modules/duckdb), wired as cmd/assistant wires it,
// on the scenario's runner, locator, settings, protected zones and
// environment: the tool "duckdb.query", Auto by default. Nothing else in
// the steps names the duckdb package.

// duckdbModuleID is the id of the module in the settings.
const duckdbModuleID = "duckdb"

// duckdbTools are the tools of the duckdb module built on d, and their
// default levels.
func duckdbTools(d cli.Deps) ([]command.Handler, []ports.PermissionRule, error) {
	return duckdb.Handlers(duckdb.Deps{Deps: d}), duckdb.Defaults(), nil
}
