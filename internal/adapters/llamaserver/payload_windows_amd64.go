//go:build windows && amd64

package llamaserver

import "embed"

// The payload of windows_amd64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/windows_amd64
var payloadFS embed.FS

const payloadDir = "payload/windows_amd64"
