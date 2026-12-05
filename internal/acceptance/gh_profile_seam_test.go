package acceptance_test

import (
	"github.com/easycraft/kleia/internal/adapters/execrun"
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/gh"
	"github.com/easycraft/kleia/internal/ports"
)

// F16-3 seam: the only place the steps of cli/gh.feature reach what F16-3
// restores (ADR 0099 "gh reaches only the GitHub host", restating
// ADR 0053; audit K-2).
//
//	internal/modules/gh (restored from b727f673, then hardened): gh.ID
//	  ("gh"), gh.Profile() cli.Profile, whose Refine reads the module's
//	  settings {"repos": ["owner/name" | "owner/*"], "host": "github.com"}
//	  (host: the GitHub host, "github.com" when unset). Its error codes,
//	  in en and fr: gh.host_refused (a HOST/ prefix, or an address whose
//	  host is not the configured one, compared without regard to case,
//	  userinfo never taken for the host), gh.repo_not_allowed,
//	  gh.repo_required, gh.endpoint_refused (a gh api path that cannot be
//	  tied to an allowed repository while the allowlist is set:
//	  repositories/…, graphql, an absolute address), gh.not_authenticated.
//	  GH_HOST is not in the profile's Env; --hostname is not a flag of
//	  gh api.
//
// ghProgramTools is then, on the same deps as demoProgramTools:
//
//	deps := cli.Deps{
//		Runner:   execrun.New(),
//		Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
//		Settings: wiring.Settings,
//		Environ:  wiring.Environ,
//	}
//	profile := gh.Profile()
//	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
//
// Nothing else in the steps names these declarations.

// ghProgramTools are the tools of the gh profile (gh.read, gh.write,
// gh.destructive) and their default permission rules.
func ghProgramTools(wiring programRunnerWiring) ([]command.Handler, []ports.PermissionRule, error) {
	deps := cli.Deps{
		Runner:   execrun.New(),
		Locator:  execrun.NewLocator(func() []string { return []string{wiring.Programs} }),
		Settings: wiring.Settings,
		Environ:  wiring.Environ,
	}
	profile := gh.Profile()
	return cli.Handlers(profile, deps), cli.Defaults(profile), nil
}
