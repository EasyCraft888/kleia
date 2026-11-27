package mailapp

import (
	"embed"

	"github.com/easycraft/kleia/internal/appscript"
)

//go:embed scripts/apple/*.js scripts/outlook/*.ps1
var scriptFiles embed.FS

// mailScripts are the files of the scripts: Apple Mail's (JXA) and classic
// Outlook's (PowerShell), each the prelude of its app followed by its own
// body.
var mailScripts = appscript.Scripts{FS: scriptFiles, Files: map[string][]string{
	string(AppleAccounts): apple("accounts.js"),
	string(AppleList):     apple("list.js"),
	string(AppleSearch):   apple("search.js"),
	string(AppleGet):      apple("get.js"),
	string(AppleHeaders):  apple("headers.js"),
	string(AppleSend):     apple("send.js"),

	string(OutlookAccounts): outlook("accounts.ps1"),
	string(OutlookList):     outlook("list.ps1"),
	string(OutlookSearch):   outlook("search.ps1"),
	string(OutlookGet):      outlook("get.ps1"),
	string(OutlookHeaders):  outlook("headers.ps1"),
	string(OutlookSend):     outlook("send.ps1"),
}}

func apple(file string) []string { return []string{"scripts/apple/common.js", "scripts/apple/" + file} }

func outlook(file string) []string {
	return []string{"scripts/outlook/common.ps1", "scripts/outlook/" + file}
}

// Source is the text of an embedded script, as it runs: the prelude of its
// app followed by its own body, both fixed at build time. Nothing else is
// ever written into a script; an unknown script is an error.
func Source(s Script) ([]byte, error) {
	return mailScripts.Source(string(s)) //nolint:wrapcheck // appscript's error names the script
}
