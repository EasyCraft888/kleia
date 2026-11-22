package acceptance_test

import (
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/modules/email/mailapp"
)

// E10-12 seam: what the steps name of classic Outlook on Windows, through
// its COM automation behind the PowerShell bridge (ADR 0022). The rest is
// the mail-app seam of E10-9 (mailapp_seam_test.go), which wires the kind
// of the scenario's app, on the same fake bridge, as cmd/assistant wires
// it: mailapp.New / mailapp.NewSender / mailapp.Connect for the kind, and
// d.Available[kind] from the fake's detection in place of
// mailapp.Detect() (the registry lookup of Outlook.Application, never a
// script run).
//
// Before E10-12, the kind is unknown to the email module and to the
// mailapp package, and every classic Outlook scenario fails on it. The
// implementation replaces the two declarations below, and only them:
// outlookClassicKind by email.KindOutlookClassic, the script names by
// mailapp.OutlookAccounts and its siblings. Classic Outlook's scripts take
// and print the same JSON as Apple Mail's (the mailapp contract); the
// fake's message ids stand for EntryIDs, its account ids for StoreIDs, both
// opaque.

// outlookClassicKind is the account kind of classic Outlook
// (email.KindOutlookClassic once it exists).
const outlookClassicKind = email.KindOutlookClassic

// outlookScripts are the scripts of classic Outlook, each with the Apple
// Mail script whose operation of the fake it stands for.
var outlookScripts = map[mailapp.Script]mailapp.Script{
	mailapp.OutlookAccounts: mailapp.AppleAccounts,
	mailapp.OutlookList:     mailapp.AppleList,
	mailapp.OutlookSearch:   mailapp.AppleSearch,
	mailapp.OutlookGet:      mailapp.AppleGet,
	mailapp.OutlookHeaders:  mailapp.AppleHeaders,
	mailapp.OutlookSend:     mailapp.AppleSend,
}

// accountsScript is the script that lists the accounts of the app of kind.
func accountsScript(kind string) string {
	if kind == outlookClassicKind {
		return "outlookAccounts"
	}
	return string(mailapp.AppleAccounts)
}

// sendScript is the script that sends from the app of kind.
func sendScript(kind string) string {
	if kind == outlookClassicKind {
		return "outlookSend"
	}
	return string(mailapp.AppleSend)
}
