// Package appdirs définit les emplacements des fichiers de l'application :
// configuration, données, plugins, base et journal. Ces emplacements sont
// codés dans le cœur et ne sont pas configurables.
package appdirs

import (
	"fmt"
	"os"
	"path/filepath"
)

// Name est le nom du dossier de l'application.
const Name = "Kleia"

// Dirs regroupe les emplacements de l'application.
type Dirs struct {
	Config   string // dossier de configuration (config.yaml)
	Data     string // données locales
	Plugins  string // plugins installés
	Database string // base SQLite
	Journal  string // journal des actions
	// Attachments holds the bytes of the files attached to messages,
	// content-addressed (ADR 0030).
	Attachments string
	// CompiledWasm holds the WebAssembly modules Kleia embeds compiled to
	// machine code (the document extractor, E17-10): code Kleia runs, so a
	// protected zone.
	CompiledWasm string
	// Knowledge is the semantic search index (knowledge.db), derived from
	// the user's sources and rebuildable at will.
	Knowledge string
	// Models holds the downloaded embedding models.
	Models string
}

// Default renvoie les emplacements sous os.UserConfigDir.
func Default() (Dirs, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Dirs{}, fmt.Errorf("appdirs : %w", err)
	}
	return In(filepath.Join(base, Name)), nil
}

// In renvoie les emplacements sous un dossier racine (tests, mode portable).
func In(root string) Dirs {
	data := filepath.Join(root, "data")
	return Dirs{
		Config:   root,
		Data:     data,
		Plugins:  filepath.Join(root, "plugins"),
		Database: filepath.Join(data, "kleia.db"),
		Journal:  filepath.Join(data, "journal"),
		// Inside Data, but listed on its own: the zone stays protected
		// whatever becomes of Data.
		Attachments:  filepath.Join(data, "attachments"),
		CompiledWasm: filepath.Join(data, "cache", "wasm"),
		Knowledge:    filepath.Join(data, "knowledge.db"),
		Models:       filepath.Join(data, "models"),
	}
}

// ConfigFile renvoie le chemin du fichier de configuration.
func (d Dirs) ConfigFile() string {
	return filepath.Join(d.Config, "config.yaml")
}

// Protected renvoie les emplacements interdits au module fichiers, quels que
// soient les dossiers autorisés par l'utilisateur.
func (d Dirs) Protected() []string {
	return []string{d.Config, d.Data, d.Plugins, d.Database, d.Journal, d.Attachments, d.CompiledWasm, d.Knowledge, d.Models}
}
