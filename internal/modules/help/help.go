// Package help is the help module: the tools help.list, help.read and
// help.search, on Kleia's user guide, so the assistant can explain how to
// use the application (ADR 0006).
//
// The guide is embedded in the binary: its content is trusted and reading
// it never taints a conversation. The module receives it as an fs.FS from
// the composition root.
package help

import (
	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

// Tool names.
const (
	ListName   = "help.list"
	ReadName   = "help.read"
	SearchName = "help.search"
)

// Defaults are the module's permission levels when no rule of the user
// matches: reading the guide runs on its own.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: ListName, Level: ports.LevelAuto},
		{Pattern: ReadName, Level: ports.LevelAuto},
		{Pattern: SearchName, Level: ports.LevelAuto},
	}
}

// Deps are the module's dependencies.
type Deps struct {
	// Guide is the loaded user guide.
	Guide *Guide
	// Language, if set, is the interface language ("" follows the system):
	// the language of the guide when the model does not ask for one.
	Language func() string
}

// Handlers returns the module's tools.
func Handlers(d Deps) []command.Handler {
	t := &tools{guide: d.Guide, language: d.Language}
	return []command.Handler{&List{t}, &Read{t}, &Search{t}}
}

// PageSummary is a page without its text (an item of ListResult).
type PageSummary struct {
	Slug     string           `json:"slug"`
	Title    string           `json:"title"`
	Sections []SectionSummary `json:"sections"`
}

// SectionSummary is a section without its text.
type SectionSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ListResult is Output.Data of help.list.
type ListResult struct {
	Lang  string        `json:"lang"`
	Pages []PageSummary `json:"pages"`
}

// ReadResult is Output.Data of help.read: where the help panel opens.
type ReadResult struct {
	Page    string `json:"page"`
	Section string `json:"section,omitempty"`
	Title   string `json:"title"`
	Lang    string `json:"lang"`
}

// SearchResult is Output.Data of help.search.
type SearchResult struct {
	Lang string `json:"lang"`
	Hits []Hit  `json:"hits"`
}
