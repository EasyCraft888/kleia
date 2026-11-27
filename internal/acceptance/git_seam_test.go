package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/git"
)

// E13-10 seam: the only place the steps reach what E13-10 creates — the
// git profile (internal/modules/git). Until E13-10 lands, the body marked
// "E13-10:" is a profile with no subcommand, so no git tool exists and the
// scenarios of git.feature fail on their assertions; the implementation
// wires it:
//
//	gitProfile: return git.Profile() (ID "git", binary "git"), the profile
//	  cmd/assistant registers in cliProfiles(), with its Refine taking the
//	  guard the runner builds (cli.Profile.Refine(call, config, guard)).
//
// Nothing else in the steps names the git package.

// gitProfile is the git profile, as cmd/assistant registers it.
func gitProfile() cli.Profile {
	return git.Profile()
}
