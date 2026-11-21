package commandtest

import (
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// Env regroupe un cœur et ses doublures.
type Env struct {
	Core     *command.Core
	Approver *Approver
	Journal  *Journal
	Log      *Log
}

// NewEnv crée un cœur dont la politique suit les paires motif, niveau
// (ex. "files.*", "auto"). Approver et Journal de deps sont remplacés par des
// doublures qui partagent le même Log.
func NewEnv(tb testing.TB, deps command.Deps, rules ...string) *Env {
	tb.Helper()
	p, err := policy.New(Rules(rules...))
	if err != nil {
		tb.Fatal(err)
	}
	log := &Log{}
	e := &Env{Approver: &Approver{Log: log}, Journal: &Journal{Log: log}, Log: log}
	deps.Policy, deps.Approver, deps.Journal = p, e.Approver, e.Journal
	core, err := command.NewCore(deps)
	if err != nil {
		tb.Fatal(err)
	}
	e.Core = core
	return e
}

// Rules construit des règles à partir de paires motif, niveau.
func Rules(pairs ...string) []ports.PermissionRule {
	var out []ports.PermissionRule
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, ports.PermissionRule{Pattern: pairs[i], Level: ports.PermissionLevel(pairs[i+1])})
	}
	return out
}

// Wrap enveloppe un handler, ou fait échouer le test.
func (e *Env) Wrap(tb testing.TB, h command.Handler) *command.Command {
	tb.Helper()
	cmd, err := e.Core.Wrap(h)
	if err != nil {
		tb.Fatal(err)
	}
	return cmd
}
