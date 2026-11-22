//go:build !((darwin || linux || windows) && (amd64 || arm64))

package llamaserver

import "embed"

// No llama-server is pinned for this target.
var payloadFS embed.FS

const payloadDir = "."
