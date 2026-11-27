package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/rclone"
	"github.com/easycraft/kleia/internal/ports"
)

// E13-11 seam: the only place the steps reach what E13-11 creates — the
// rclone profile (internal/modules/rclone). Until E13-11 lands, the body
// below is a profile with no subcommand, so no rclone tool exists and the
// scenarios of rclone.feature fail on their assertions; the implementation
// replaces it, and only it, with:
//
//	rcloneProfile: return rclone.Profile() (ID "rclone", binary "rclone"),
//	  the profile cmd/assistant registers in cliProfiles(), whose Probe is
//	  ["listremotes", "--long"] and whose settings are {"remotes": [...]}
//	  (rclone.Config{Remotes}).
//
// Nothing else in the steps names the rclone package: the steps write the
// settings as JSON, {"remotes": [...]}, under rcloneID.

// rcloneID is the id of the module and the prefix of its tools.
const rcloneID = "rclone"

// rcloneProfile is the rclone profile, as cmd/assistant registers it.
func rcloneProfile() cli.Profile {
	return rclone.Profile()
}

// rcloneStartZones are the protected zones cmd/assistant adds when it finds
// rclone at start: the rclone.conf files next to the program.
func rcloneStartZones(locator ports.BinaryLocator) []string {
	return rclone.StartZones(locator)
}
