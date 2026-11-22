//go:build linux && arm64

package llamaserver

import "embed"

// The payload of linux_arm64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/linux_arm64
var payloadFS embed.FS

const payloadDir = "payload/linux_arm64"
