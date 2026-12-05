package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/bash"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// F16-6 seam: the only place the steps of cli/bash.feature reach what F16-6
// restores (ADR 0099, restating ADR 0054), wired as cmd/assistant does.
//
//	internal/modules/bash (restored from b727f673): bash.ID ("bash"),
//	  bash.RunName ("bash.run"), bash.Deps{Deps: cli.Deps, Sandbox,
//	  Temp}, bash.New, bash.Defaults (bash.run "to confirm"), bash.Config
//	  {network, unsandboxed}, bash.Manifest (privileged, off by default);
//	  the code bash.sandbox_unavailable (en and fr). bash.run's
//	  confirmation has the view cli.View and the details "command" (the
//	  script, explain.CommandDetail), "folder", "sandbox" (the sandbox's
//	  name, "none" without one) and "network" ("on" or "off"); its
//	  successful output declares the facts "script", "exit_code" and
//	  "output_bytes" (command.Output.Journal).
//
// bashTools is then, with execrun.New() as the runner and
// execrun.NewLocator(func() []string { return []string{wiring.Programs} })
// as the locator:
//
//	tool := bash.New(bash.Deps{
//		Deps: cli.Deps{
//			Runner:   execrun.New(),
//			Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
//			Settings: wiring.Settings,
//			Environ:  wiring.Environ,
//		},
//		Sandbox: wiring.Sandbox,
//	})
//	return []command.Handler{tool}, bash.Defaults(), nil
//
// Nothing else in the steps names these declarations.

// bashToolWiring is what bash.run is built from.
type bashToolWiring struct {
	// Programs is the folder the locator searches: where the fake bash is.
	Programs string
	// Settings hold the allowed folders and the module "bash" with its
	// settings.
	Settings func() ports.Settings
	Environ  func() []string
	// Sandbox confines the script: the scenario's fake.
	Sandbox ports.Sandbox
}

// bashModule is the id of the module, and of its settings.
const bashModule = "bash"

// bashRunTool is the tool the model calls.
const bashRunTool = "bash.run"

// bashTools are bash.run and its default permission rules.
func bashTools(wiring bashToolWiring) ([]command.Handler, []ports.PermissionRule, error) {
	tool := bash.New(bash.Deps{
		Deps: cli.Deps{
			Runner:   execrun.New(),
			Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
			Settings: wiring.Settings,
			Environ:  wiring.Environ,
		},
		Sandbox: wiring.Sandbox,
	})
	return []command.Handler{tool}, bash.Defaults(), nil
}
