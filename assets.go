// Package kleia embarque les ressources du frontend compilé.
package kleia

import "embed"

// Frontend contient frontend/dist, produit par le build du frontend.
//
//go:embed all:frontend/dist
var Frontend embed.FS
