package mailapp

import (
	"embed"
	"fmt"
)

//go:embed scripts/apple/*.js
var scriptFiles embed.FS

// appleScripts are the files of the Apple Mail scripts.
var appleScripts = map[Script]string{
	AppleAccounts: "accounts.js",
	AppleList:     "list.js",
	AppleSearch:   "search.js",
	AppleGet:      "get.js",
	AppleHeaders:  "headers.js",
	AppleSend:     "send.js",
}

// Source is the text of an embedded script, as it runs: the prelude of its
// app followed by its own body, both fixed at build time. Nothing else is
// ever written into a script; an unknown script is an error.
func Source(s Script) ([]byte, error) {
	name, ok := appleScripts[s]
	if !ok {
		return nil, fmt.Errorf("mailapp: no script %q", s)
	}
	prelude, err := scriptFiles.ReadFile("scripts/apple/common.js")
	if err != nil {
		return nil, fmt.Errorf("mailapp: %w", err)
	}
	body, err := scriptFiles.ReadFile("scripts/apple/" + name)
	if err != nil {
		return nil, fmt.Errorf("mailapp: %w", err)
	}
	return append(append(prelude, '\n'), body...), nil
}
