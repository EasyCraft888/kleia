// Package contacts is the contacts module (epic E28, ADR 0081): the
// user's contacts and their groups, read and written through one port
// whatever their source.
//
// A source is an account kind of the module (ADR 0019). Its adapter
// provides a ContactBook, which lists the groups and the contacts and
// reads one contact, and a ContactEditor, which creates and updates
// contacts; each comes from its own factory in Deps, by kind (Deps.Open,
// Deps.OpenEditor), as the calendar module's Calendar and Editor do. A
// kind without an editor is read-only. Adding a source is registering its
// kind (RegisterKind, from a file of its own such as kinds_oauth.go) and
// adding its factories and connect step to Deps: nothing else changes.
//
// The kinds google and microsoft are the contacts of the connected Gmail
// and Outlook email accounts, turned on from Settings › Contacts: each is
// an account of this module, signed in again with the contacts scopes
// only, with a refresh token of its own. The email account and its token
// are never written. The candidates come from Deps.Connected, built by
// cmd/assistant from the email settings: this package never imports the
// email nor the calendar module.
//
// The adapters live in sub-packages: contacts/google (Google People API)
// and contacts/graph (Microsoft Graph), over the HTTP client of
// contacts/conthttp.
//
// Everything a contact holds is third-party content. Search is List with
// a text: every adapter lists, then filters with MatchText (Select), so
// every source answers the same way. A contact reference is
// "<account>[.<stamp>]:<opaque>" (Ref); the opaque part is encoded and
// decoded by the adapter only (EncodeID, DecodeID). A group reference is
// "<account>[.<stamp>]:<group id>" (GroupRef).
package contacts
