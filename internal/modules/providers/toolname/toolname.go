// Package toolname translates the core's tool names (files.read) into names
// accepted by the providers' APIs, which only allow letters, digits, "_" and
// "-". Core names never contain "-": the translation is reversible.
package toolname

import "strings"

// Encode translates a core name into an API name.
func Encode(name string) string {
	return strings.ReplaceAll(name, ".", "-")
}

// Decode translates a name received from the API into a core name.
func Decode(name string) string {
	return strings.ReplaceAll(name, "-", ".")
}
