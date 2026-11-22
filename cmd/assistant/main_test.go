package main

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func switchedEmail(on bool) ports.Settings {
	return ports.Settings{Modules: map[string]ports.ModuleConfig{email.ID: {Enabled: on, Config: json.RawMessage(`{}`)}}}
}

// TestModuleToolsFollowTheSwitch: switching the email module off removes
// its tools at once, switching it on brings them back, once.
func TestModuleToolsFollowTheSwitch(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	built := 0
	m := &moduleTools{
		wrap: env.Core.Wrap, tools: tools, modules: []module.Module{email.Module{}},
		handlers: map[string]func() []command.Handler{email.ID: func() []command.Handler {
			built++
			return email.Tools(email.Deps{})
		}},
	}
	has := func() bool { return slices.Contains(tools.Names(), email.ToolList) }

	if err := m.sync(switchedEmail(false)); err != nil || has() {
		t.Fatalf("off at startup: tools %v, err %v", tools.Names(), err)
	}
	if err := m.sync(switchedEmail(true)); err != nil || !has() {
		t.Fatalf("switched on: tools %v, err %v", tools.Names(), err)
	}
	// Another change of the settings: no duplicate registration.
	if err := m.sync(switchedEmail(true)); err != nil || built != 1 {
		t.Fatalf("saved again: built %d times, err %v", built, err)
	}
	if err := m.sync(switchedEmail(false)); err != nil || has() {
		t.Fatalf("switched off: tools %v, err %v", tools.Names(), err)
	}
	if err := m.sync(switchedEmail(true)); err != nil || !has() || built != 2 {
		t.Fatalf("on again: tools %v, built %d, err %v", tools.Names(), built, err)
	}
}

func TestModuleToolsRegistrationFailure(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	tools := registry.New()
	m := &moduleTools{
		wrap: env.Core.Wrap, tools: tools, modules: []module.Module{email.Module{}},
		handlers: map[string]func() []command.Handler{email.ID: func() []command.Handler {
			h := commandtest.NewHandler(email.ToolList)
			return []command.Handler{h, h} // the same name twice
		}},
	}
	if err := m.sync(switchedEmail(true)); err == nil {
		t.Fatal("a duplicate tool was registered")
	}
	if len(tools.Names()) != 0 {
		t.Errorf("tools left: %v", tools.Names())
	}
}

func TestCatalogue(t *testing.T) {
	tester := email.NewAccountTester(email.Deps{})
	c := catalogue{modules: []module.Module{email.Module{}}, testers: map[string]module.AccountTester{email.ID: tester}}
	if got := c.Manifests(); len(got) != 1 || got[0].ID != email.ID {
		t.Errorf("manifests %+v", got)
	}
	if c.Tester(email.ID) != tester || c.Tester("notes") != nil {
		t.Error("testers by module")
	}
}

func TestCheckIMAPSMTPRefusesAnInvalidAccount(t *testing.T) {
	for _, side := range []string{module.SideRead, module.SideSend} {
		if err := checkIMAPSMTP(context.Background(), side, email.Account{}, nil); err == nil {
			t.Errorf("%s: an empty account was checked", side)
		}
	}
}
