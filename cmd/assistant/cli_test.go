package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/modules/bash"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/contacts"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func sampleProfile() cli.Profile {
	return cli.Profile{ID: "sample", Binary: "sample", Commands: []cli.Command{
		{Path: []string{"list"}, Effect: cli.Read},
		{Path: []string{"remove"}, Effect: cli.Destructive, Args: 1},
	}}
}

// bash.run and every profile are privileged modules, off by default, with
// a tool per effect class a profile has, and their default levels: a
// script always asks.
func TestCLIModulesWrapBashAndEveryProfile(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	modules, err := cliModules(env.Core, cli.Deps{}, []cli.Profile{sampleProfile()})
	if err != nil {
		t.Fatal(err)
	}
	if len(modules) != 2 {
		t.Fatalf("modules %+v", modules)
	}
	for _, wrapped := range modules {
		if !wrapped.Manifest.Privileged || wrapped.Manifest.EnabledByDefault {
			t.Errorf("module %s: privileged %t, on by default %t", wrapped.Manifest.ID, wrapped.Manifest.Privileged, wrapped.Manifest.EnabledByDefault)
		}
	}
	if modules[0].Manifest.ID != bash.ID || len(modules[0].Commands) != 1 || modules[0].Commands[0].Spec().Name != bash.RunName {
		t.Errorf("bash module %+v", modules[0])
	}
	var names []string
	for _, wrapped := range modules[1].Commands {
		names = append(names, wrapped.Spec().Name)
	}
	if modules[1].Manifest.ID != "sample" || !slices.Equal(names, []string{"sample.read", "sample.destructive"}) {
		t.Errorf("sample module %s, tools %v", modules[1].Manifest.ID, names)
	}
	rules := cliDefaults([]cli.Profile{sampleProfile()})
	if len(rules) != 4 || rules[0] != (ports.PermissionRule{Pattern: bash.RunName, Level: ports.LevelConfirm}) ||
		rules[1].Pattern != "sample.read" || rules[1].Level != ports.LevelAuto {
		t.Errorf("defaults %+v", rules)
	}
}

// Every profile is a module of its own, and bash.run one more; all are off
// until the user enables them.
func TestEveryProfileIsAModule(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	modules, err := cliModules(env.Core, cli.Deps{}, cliProfiles())
	if err != nil || len(modules) != len(cliProfiles())+1 {
		t.Fatalf("modules %v, %v", modules, err)
	}
	var ids []string
	for _, module := range modules {
		ids = append(ids, module.Manifest.ID)
		if module.Manifest.EnabledByDefault {
			t.Errorf("%s is on by default", module.Manifest.ID)
		}
	}
	if !slices.Contains(ids, "pandoc") {
		t.Errorf("modules %v, want pandoc", ids)
	}
}

type locatorOf map[string]bool

func (locator locatorOf) Locate(name string) (string, error) {
	if locator[name] {
		return "/usr/bin/" + name, nil
	}
	return "", ports.ErrBinaryMissing
}

func TestCatalogueTellsWhetherAProgramIsInstalled(t *testing.T) {
	if (catalogue{}).ProgramInstalled("gh") {
		t.Error("no locator: installed")
	}
	programs := catalogue{programs: locatorOf{"gh": true}}
	if !programs.ProgramInstalled("gh") || programs.ProgramInstalled("pandoc") {
		t.Error("ProgramInstalled does not follow the locator")
	}
}

// The ids no MCP server may take cover every prefix of a built-in tool's
// default rule, every built-in module, on or off, and every program profile
// (ADR 0099, audit K-13): a new built-in prefix fails here until it is
// reserved.
func TestEveryBuiltInPrefixIsReserved(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{})
	modules, err := builtinModules(env.Core, registry.New(), func() ports.Settings { return ports.Settings{} }, emptyKeychain{}, nil, nil, nil,
		email.Deps{}, commandtest.NewHandler("knowledge.search"), calendar.Deps{}, contacts.Deps{}, cli.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	prefixes := map[string]bool{}
	for _, rule := range defaultRules() {
		prefix, _, _ := strings.Cut(rule.Pattern, ".")
		prefixes[prefix] = true
	}
	for _, manifest := range modules.Manifests() {
		prefixes[manifest.ID] = true
	}
	for _, profile := range cliProfiles() {
		prefixes[profile.ID] = true
	}
	for prefix := range prefixes {
		if !ports.ReservedServerID(prefix) {
			t.Errorf("%q is a built-in prefix an MCP server may take", prefix)
		}
	}
	if len(prefixes) < 10 {
		t.Errorf("only %d prefixes derived: %v", len(prefixes), prefixes)
	}
}
