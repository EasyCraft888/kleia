//go:build darwin && arm64

package llamaserver

import "embed"

// The payload of darwin_arm64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/darwin_arm64
var payloadFS embed.FS

const payloadDir = "payload/darwin_arm64"
