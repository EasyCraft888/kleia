// Package appdirs defines the locations of the application's files:
// configuration, data, plugins, database and journal. These locations are
// hard-coded in the core and are not configurable.
package appdirs

import (
	"fmt"
	"os"
	"path/filepath"
)

// Name is the name of the application's folder.
const Name = "Kleia"

// Dirs groups the application's locations.
type Dirs struct {
	Config   string // configuration folder (config.yaml)
	Data     string // local data
	Plugins  string // installed plugins
	Database string // SQLite database
	Journal  string // action journal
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
	// Sandbox holds the scratch folders of sandboxed processes (ADR 0041):
	// the only place they may write, and a zone no tool may touch.
	Sandbox string
}

// Default returns the locations under os.UserConfigDir.
func Default() (Dirs, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Dirs{}, fmt.Errorf("appdirs: %w", err)
	}
	return In(filepath.Join(base, Name)), nil
}

// In returns the locations under a root folder (tests, portable mode).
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
		Sandbox:      filepath.Join(data, "sandbox"),
	}
}

// ConfigFile returns the path of the configuration file.
func (d Dirs) ConfigFile() string {
	return filepath.Join(d.Config, "config.yaml")
}

// Protected returns the locations forbidden to the files module, whatever the
// folders the user allows.
func (d Dirs) Protected() []string {
	return []string{d.Config, d.Data, d.Plugins, d.Database, d.Journal, d.Attachments, d.CompiledWasm, d.Knowledge, d.Models, d.Sandbox}
}
