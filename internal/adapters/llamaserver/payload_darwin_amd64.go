//go:build darwin && amd64

package llamaserver

import "embed"

// The payload of darwin_amd64: empty (only its .gitignore) until tools/fetchllama
// writes it.
//
//go:embed all:payload/darwin_amd64
var payloadFS embed.FS

const payloadDir = "payload/darwin_amd64"
