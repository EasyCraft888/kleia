// Package kleia embeds the compiled frontend resources.
package kleia

import "embed"

// Frontend holds frontend/dist, produced by the frontend build.
//
//go:embed all:frontend/dist
var Frontend embed.FS
