//go:build windows && arm64

package llamaserver

import "embed"

// The payload of windows_arm64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/windows_arm64
var payloadFS embed.FS

const payloadDir = "payload/windows_arm64"
