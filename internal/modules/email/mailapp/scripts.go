package mailapp

import (
	"embed"
	"fmt"
)

//go:embed scripts/apple/*.js scripts/outlook/*.ps1
var scriptFiles embed.FS

// source is where a script lives: the folder of its app, which holds the
// app's prelude, and its own file.
type source struct {
	dir, prelude, file string
}

// sources are the files of the scripts: Apple Mail's (JXA) and classic
// Outlook's (PowerShell).
var sources = map[Script]source{
	AppleAccounts: {"apple", "common.js", "accounts.js"},
	AppleList:     {"apple", "common.js", "list.js"},
	AppleSearch:   {"apple", "common.js", "search.js"},
	AppleGet:      {"apple", "common.js", "get.js"},
	AppleHeaders:  {"apple", "common.js", "headers.js"},
	AppleSend:     {"apple", "common.js", "send.js"},

	OutlookAccounts: {"outlook", "common.ps1", "accounts.ps1"},
	OutlookList:     {"outlook", "common.ps1", "list.ps1"},
	OutlookSearch:   {"outlook", "common.ps1", "search.ps1"},
	OutlookGet:      {"outlook", "common.ps1", "get.ps1"},
	OutlookHeaders:  {"outlook", "common.ps1", "headers.ps1"},
	OutlookSend:     {"outlook", "common.ps1", "send.ps1"},
}

// Source is the text of an embedded script, as it runs: the prelude of its
// app followed by its own body, both fixed at build time. Nothing else is
// ever written into a script; an unknown script is an error.
func Source(s Script) ([]byte, error) {
	src, ok := sources[s]
	if !ok {
		return nil, fmt.Errorf("mailapp: no script %q", s)
	}
	prelude, err := scriptFiles.ReadFile("scripts/" + src.dir + "/" + src.prelude)
	if err != nil {
		return nil, fmt.Errorf("mailapp: %w", err)
	}
	body, err := scriptFiles.ReadFile("scripts/" + src.dir + "/" + src.file)
	if err != nil {
		return nil, fmt.Errorf("mailapp: %w", err)
	}
	return append(append(prelude, '\n'), body...), nil
}
