// Package calendar is the calendar module (epic E29, ADR 0080): the
// user's events, read and written through one port whatever their source.
//
// A source is an account kind of the module (ADR 0019). Its adapter
// provides a Calendar, which lists the calendars, the occurrences of a
// window and one event, and an Editor, which creates, updates and deletes
// events; each comes from its own factory in Deps, by kind (Deps.Open,
// Deps.OpenEditor), as the email module's Mailbox and Sender do. A kind
// without an editor is read-only. Adding a source is adding its kind to
// the manifest and its factories and connect step to Deps: nothing else
// changes.
//
// The kinds google and microsoft are the calendars of the connected Gmail
// and Outlook email accounts, turned on from Settings › Calendar: each is
// an account of this module, signed in again with the calendar scopes
// only, with a refresh token of its own. The email account and its token
// are never written. The candidates come from Deps.Connected, built by
// cmd/assistant from the email settings: this package never imports the
// email module.
//
// The adapters live in sub-packages: calendar/google (Google Calendar API
// v3) and calendar/graph (Microsoft Graph). calendar/ical parses iCalendar
// events and expands their occurrences, for the sources that expand
// locally (CalDAV, .ics files, Calendar.app).
//
// Everything an event holds is third-party content. An event reference is
// "<account>[.<stamp>]:<opaque>" (Ref); the opaque part is encoded and
// decoded by the adapter only (EncodeID, DecodeID). The module never reads
// the clock nor the local zone itself: Deps.Now and Deps.Zone give them.
package calendar
