package calapp

import (
	"embed"

	"github.com/easycraft/kleia/internal/appscript"
)

//go:embed scripts/apple/*.js scripts/outlook/*.ps1
var scriptFiles embed.FS

// scripts are the files of the scripts: Calendar's (JXA) and classic
// Outlook's (PowerShell), each the prelude of its app followed by its own
// body. Nothing else is ever written into a script.
var scripts = appscript.Scripts{FS: scriptFiles, Files: map[string][]string{
	string(AppleCalendars): apple("calendars.js"),
	string(AppleEvents):    apple("events.js"),
	string(AppleGet):       apple("get.js"),
	string(AppleCreate):    apple("create.js"),
	string(AppleUpdate):    apple("update.js"),
	string(AppleDelete):    apple("delete.js"),

	string(OutlookAccounts):  outlook("accounts.ps1"),
	string(OutlookCalendars): outlook("calendars.ps1"),
	string(OutlookEvents):    outlook("events.ps1"),
	string(OutlookGet):       outlook("get.ps1"),
	string(OutlookCreate):    outlook("create.ps1"),
	string(OutlookUpdate):    outlook("update.ps1"),
	string(OutlookDelete):    outlook("delete.ps1"),
}}

func apple(file string) []string {
	return []string{"scripts/apple/common.js", "scripts/apple/" + file}
}

func outlook(file string) []string {
	return []string{"scripts/outlook/common.ps1", "scripts/outlook/" + file}
}

// Source is the text of an embedded script, as it runs; an unknown script
// is an error.
func Source(s Script) ([]byte, error) {
	return scripts.Source(string(s)) //nolint:wrapcheck // appscript's error names the script
}
