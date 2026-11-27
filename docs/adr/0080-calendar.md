# 0080 – Calendar

- Status: accepted
- Date: 2026-11-27

## Context

Epic E29 gives Kleia the user's calendar: list, search and read events,
then create, update and delete them. The sources are the connected Google
and Microsoft accounts, macOS Calendar.app and classic Outlook on Windows,
CalDAV servers and local `.ics` files.

The email module already solved most of the neighbouring problems: module
accounts and references ([ADR 0019](0019-module-accounts.md)), OAuth
sign-in ([ADR 0027](0027-oauth-sign-in-for-mail-providers.md)), installed
apps through their automation interface
([ADR 0029](0029-mail-app-automation.md)), one bounded read before
approval ([ADR 0026](0026-reply-threading.md)) and contamination
([ADR 0048](0048-configurable-contamination.md)). A calendar adds its own:
recurring events, time zones, all-day events, an event that can notify
other people when it changes, and a mail account whose token must not be
widened to reach the calendar.

This record decides how the calendar module reads and writes events before
any adapter is written.

## Decision

### Accounts

**A Google or Microsoft calendar is an account of the `calendar` module,
never a capability of the email account.** Its kinds are `google` and
`microsoft`; its config `{mailAccount, address, tenant?, clientId?}` is
read-only, copied from the email account at connect time; its secret
`refreshtoken` lives under `module/calendar/accounts/<id>/refreshtoken`;
it has its own stamp (ADR 0019).

- It is created from Settings › Calendar for one connected `gmail` or
  `outlook` email account: a sign-in asking **the calendar scopes only**,
  with `login_hint` set to the address. Another address coming back is
  `calendar.account_mismatch {account}`.
- The account id is the email account's id; when a `caldav` or `ics`
  account already holds it, `calendar.account_id_taken {account}`.
- The candidates come from `calendar.Deps.Connected func() []calendar.Identity`,
  built by `cmd/assistant` from the email config: the calendar module never
  imports the email module.
- Turning the calendar off deletes the calendar account and its token.
  Deleting the email account does not cascade.
- **The email account and its token are never written.** ADR 0027 is
  unchanged.

Contacts (epic E28) follow the same rule.

### Scopes

- Google: Kleia's client, `https://www.googleapis.com/auth/calendar.events`
  and `https://www.googleapis.com/auth/calendar.calendarlist.readonly`.
  Kleia's Google consent screen declares them; they are verified together
  with E28's contacts scopes.
- Microsoft: the email account's own client and tenant,
  `offline_access User.Read Calendars.ReadWrite`. A user with their own app
  registration adds the Calendar permission to it (user guide).
- A refused or missing scope is `calendar.scope_missing {account}`; mail
  keeps working.

### The OAuth package

`internal/modules/email/oauth` moves to `internal/oauth`, with its own
sentinel errors and the scopes as a parameter. The email module maps the
sentinels to `email.*` codes, the calendar module to `calendar.*`. One
`oauth.Cache` is wired by `cmd/assistant` for every module (precedent:
`internal/oauthloopback`). Calendar tokens are their own: there is no
rotation race with the mail token. The move is made by the first ticket
that needs it (E29-2).

### The port

The port is module-level, in `internal/modules/calendar`, as `Mailbox` and
`Sender` are for email:

- `Calendar`:
  - `Calendars(ctx) ([]Info, error)` with `Info{ID, Name, ReadOnly}`;
  - `Events(ctx, Query) ([]Event, error)` with
    `Query{Calendars, From, To, Text, Limit}`;
  - `Get(ctx, EventID) (Event, error)`.
- `Editor`:
  - `Create(ctx, calendarID, Draft) (EventID, error)`;
  - `Update(ctx, EventID, Patch, version) error`;
  - `Delete(ctx, EventID, version) error`.

Each comes from its own per-kind factory, `Deps.Open` and
`Deps.OpenEditor`. Search is `Events` with a text: whatever the adapter
does server-side, the module applies one `MatchText` (title, location,
description, attendee names and addresses) so every source answers the
same way. A kind without an editor, or a calendar whose `ReadOnly` is
true, refuses a write with `calendar.read_only {account}` **before
approval**.

### The event

An event carries its start and end, its IANA zone, an all-day flag, title,
location, description, organizer, attendees, `Recurring`, `SeriesID`,
a version (etag) and `availability`. `availability` is a closed enum
`busy | free | tentative | out_of_office | unknown`, mapped per provider
(Graph `showAs`; Google `transparency` and `eventType`; iCalendar `TRANSP`;
Outlook `BusyStatus`). An unmapped value is `unknown`. It is read-only in
V0.

### References

An event reference is `<account>[.<stamp>]:<opaque>` (ADR 0019). The opaque
part is base64url, version byte first, at most 512 bytes, encoded and
decoded by the adapter only:

| Source | Opaque content |
| --- | --- |
| Google | calendar id + event or instance id |
| Microsoft Graph | ImmutableId |
| CalDAV | href + UID (+ RECURRENCE-ID) |
| `.ics` | file + UID (+ RECURRENCE-ID) |
| Calendar.app | calendar id + uid (+ occurrence date) |
| Outlook (COM) | EntryID (+ occurrence start) |

An unknown or stale reference is `calendar.event_not_found`; a stamp
mismatch is `calendar.unknown_account`.

### Recurring events

**Reads return expanded occurrences in a window.** The default window is
the start of today to +7 days, in the user's zone; a window spans at most
92 days and returns at most 200 events, truncation being reported in
`limits`.

- Google (`singleEvents=true`), Graph (`calendarView` with
  `Prefer: IdType="ImmutableId"`) and Outlook COM (`IncludeRecurrences`)
  expand server-side.
- CalDAV, `.ics` and Calendar.app expand locally with
  `github.com/emersion/go-ical` and `github.com/teambition/rrule-go`. The
  CalDAV `<C:expand>` request is not used.

`calendar.read` opens an occurrence or a series reference. Update and
delete take a required `apply: occurrence | series`, with no default.
Creating a recurring event and "this and following" are out of V0.

### Time zones

- A timed value is RFC 3339 with an offset; an all-day value is
  `YYYY-MM-DD` with an exclusive end. A floating input time (no offset) is
  `invalid_args`. `timeZone` is optional and defaults to the user's.
- `calendar.Deps{Now, Zone}` are injected by `cmd/assistant`: `TZ`, else
  `/etc/localtime`, else the Windows registry mapped through CLDR
  `windowsZones`. The module never reads `time.Local` or the clock itself.
- The list and search outputs echo the window, `now` and the user's zone:
  the system prompt carries no date.
- A floating time read from an `.ics` file is read in the user's zone.

### What is untrusted

The read tools are `Output: Untrusted`, in a new taint family `calendar`
(`ports.SourceCalendar`, added to the ADR 0048 list and to Settings ›
Contamination). Everything an event holds is third-party, organizer and
attendees included; a Graph HTML body becomes text. The write tools are
`Output: Trusted`: their data is the reference and the fields the model
wrote.

### Preparation

- `calendar.update` and `calendar.delete` prepare with one read-only
  `Calendar.Get` within `calendar.LookupTimeout` (15 s) — a second lookup
  allowed by ADR 0026. `Spec.Fixed` holds `account` and `version` (the
  etag); Run writes with If-Match. An event changed since is
  `calendar.event_changed`: it is never overwritten.
- `Details` carry `eventTitle`, `eventStart`, `eventCalendar`,
  `eventRecurring` and `apply`, sanitized as ADR 0026 says, not journaled.
- `calendar.create` prepares from the settings only: the only enabled
  account, the account's default calendar.
- The three writes are `OnceOnly`: they can notify attendees from the
  user's identity.

### Installed apps

The ADR 0029 bridge runner moves to `internal/appscript`
(`Bridge.Run(ctx, script, args, out)`, script names from the caller's
`embed.FS`); each module keeps its own closed scripts. `calendar/calapp`
provides the kinds `apple_calendar` (JXA, `whose` on the window plus local
expansion) and `outlook_classic` (COM `Items.Restrict` with
`IncludeRecurrences`), offered by detection (`Deps.Available`, no Apple
event before Connect). Codes: `calendar.automation_denied`,
`calendar.app_unavailable`, `calendar.app_account_missing`.

### CalDAV and `.ics`

- `caldav`: config `{url, username, calendar}` plus the secret `password`;
  HTTPS only (`calendar.tls_required`); RFC 6764 discovery;
  `github.com/emersion/go-webdav/caldav`; the default calendar is chosen
  at connect time. Writes use the ETag with If-Match; an occurrence is a
  RECURRENCE-ID override or an EXDATE, a series is a rewrite of the VEVENT.
- `ics`: config `{path}`, a file or a folder (non-recursive `*.ics`),
  checked by fsguard when saved and at every read
  (`calendar.path_not_allowed`). Read-only, reread on every call: no
  watcher, no `webcal:` subscription.

### Indexing

Events are indexed as `event` sources of
[ADR 0064](0064-search-scopes.md). The ticket that indexes them (E29-6)
writes its own record amending the `event` row.

### The agenda panel

The agenda panel reads through `calendar.Agenda` via
`wails.CalendarService.Events(from, to)`, outside the core, as the Emails
panel does: no body, no attendees.

### Out of scope

- E22 (Schedules) reminders stay separate from calendar events.
- No free-slot tool: the model uses `calendar.list`.
- Free/busy across people, and replies to invitations beyond an event
  update.

## Consequences

- One port and one set of tools serve every source; a new source is a new
  adapter behind the factories, with no tool change.
- The mail token is never widened: a user can grant mail without the
  calendar, and revoke the calendar without touching mail. A Google or
  Microsoft user signs in once more to turn the calendar on.
- The OAuth package and the app bridge become shared infrastructure, moved
  out of the email module with their behaviour unchanged.
- Local expansion of recurrences adds two dependencies
  (`go-ical`, `rrule-go`) and `go-webdav` for CalDAV.
- Writes ask every time and never overwrite an event changed since its
  preparation.
