package command_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

// env regroupe un cœur et ses doublures.
type env struct {
	core     *command.Core
	approver *commandtest.Approver
	journal  *commandtest.Journal
	log      *commandtest.Log
}

// newEnv crée un cœur dont la politique suit les paires motif, niveau.
func newEnv(t *testing.T, deps command.Deps, rules ...string) *env {
	t.Helper()
	var rs []ports.PermissionRule
	for i := 0; i+1 < len(rules); i += 2 {
		rs = append(rs, ports.PermissionRule{Pattern: rules[i], Level: ports.PermissionLevel(rules[i+1])})
	}
	p, err := policy.New(rs)
	if err != nil {
		t.Fatal(err)
	}
	log := &commandtest.Log{}
	e := &env{approver: &commandtest.Approver{Log: log}, journal: &commandtest.Journal{Log: log}, log: log}
	deps.Policy, deps.Approver, deps.Journal = p, e.approver, e.journal
	core, err := command.NewCore(deps)
	if err != nil {
		t.Fatal(err)
	}
	e.core = core
	return e
}

// newCore crée un cœur où tous les outils sont automatiques.
func newCore(t *testing.T) *command.Core {
	t.Helper()
	return newEnv(t, command.Deps{}, "*", "auto").core
}

func (e *env) wrap(t *testing.T, h command.Handler) *command.Command {
	t.Helper()
	cmd, err := e.core.Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	return cmd
}
