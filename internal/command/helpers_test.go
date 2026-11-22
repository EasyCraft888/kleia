package command_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
)

// env enriches commandtest.Env with shortcuts specific to these tests.
type env struct {
	*commandtest.Env
	core     *command.Core
	approver *commandtest.Approver
	journal  *commandtest.Journal
	log      *commandtest.Log
}

func newEnv(t *testing.T, deps command.Deps, rules ...string) *env {
	t.Helper()
	e := commandtest.NewEnv(t, deps, rules...)
	return &env{Env: e, core: e.Core, approver: e.Approver, journal: e.Journal, log: e.Log}
}

// newCore creates a core where every tool is automatic.
func newCore(t *testing.T) *command.Core {
	t.Helper()
	return newEnv(t, command.Deps{}, "*", "auto").core
}

func (e *env) wrap(t *testing.T, h command.Handler) *command.Command {
	t.Helper()
	return e.Wrap(t, h)
}
