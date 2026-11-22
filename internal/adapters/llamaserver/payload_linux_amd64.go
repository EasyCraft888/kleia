//go:build linux && amd64

package llamaserver

import "embed"

// The payload of linux_amd64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/linux_amd64
var payloadFS embed.FS

const payloadDir = "payload/linux_amd64"
