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
	// Knowledge is the semantic search index (knowledge.db), derived from
	// the user's sources and rebuildable at will.
	Knowledge string
	// Models holds the downloaded models (the speech models of the local
	// transcription; no embedding model since E38-17).
	Models string
	// Installation is the file holding this installation's id, a random
	// UUID: the toolkit's gateway keeps one semantic index per computer
	// (ADR 0084 § Index). It never goes in the settings.
	Installation string
	// Outgoing holds the private copies of the files an email attaches
	// through a mail app (Apple Mail, classic Outlook), one send folder per
	// email, deleted once the app no longer needs them (ADR 0085).
	Outgoing string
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
		Attachments: filepath.Join(data, "attachments"),
		Knowledge:   filepath.Join(data, "knowledge.db"),
		Models:      filepath.Join(data, "models"),
		// The id of this installation (ADR 0084 § Index).
		Installation: filepath.Join(data, "installation-id"),
		// Inside Data, but listed on its own, as Attachments.
		Outgoing: filepath.Join(data, "outgoing"),
	}
}

// ConfigFile returns the path of the configuration file.
func (d Dirs) ConfigFile() string {
	return filepath.Join(d.Config, "config.yaml")
}

// Protected returns the locations forbidden to the files module, whatever the
// folders the user allows.
func (d Dirs) Protected() []string {
	return []string{d.Config, d.Data, d.Plugins, d.Database, d.Journal, d.Attachments, d.Knowledge, d.Models, d.Installation, d.Outgoing}
}
