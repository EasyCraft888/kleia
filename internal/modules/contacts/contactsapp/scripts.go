package contactsapp

import (
	"embed"

	"github.com/easycraft/kleia/internal/appscript"
)

//go:embed scripts/apple/*.js scripts/outlook/*.ps1
var scriptFiles embed.FS

// scripts are the files of the scripts: Contacts' (JXA) and classic
// Outlook's (PowerShell), each the prelude of its app followed by its own
// body. Nothing else is ever written into a script.
var scripts = appscript.Scripts{FS: scriptFiles, Files: map[string][]string{
	string(AppleGroups): apple("groups.js"),
	string(ApplePeople): apple("people.js"),
	string(AppleGet):    apple("get.js"),

	string(OutlookAccounts): outlook("accounts.ps1"),
	string(OutlookGroups):   outlook("groups.ps1"),
	string(OutlookPeople):   outlook("people.ps1"),
	string(OutlookGet):      outlook("get.ps1"),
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
