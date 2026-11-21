// Package toolname traduit les noms d'outils du cœur (files.read) en noms
// acceptés par les API des fournisseurs, qui n'autorisent que lettres,
// chiffres, « _ » et « - ». Les noms du cœur ne contiennent jamais « - » :
// la traduction est réversible.
package toolname

import "strings"

// Encode traduit un nom du cœur en nom pour l'API.
func Encode(name string) string {
	return strings.ReplaceAll(name, ".", "-")
}

// Decode traduit un nom reçu de l'API en nom du cœur.
func Decode(name string) string {
	return strings.ReplaceAll(name, "-", ".")
}
