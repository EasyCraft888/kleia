# Architecture

Kleia is a Wails v3 desktop application: a Go backend and a React interface
in strict TypeScript, served in the system's native WebView.

This page gives the overview. The details are in the
[functional specifications](../design/specifications.md) and the reasons
for each choice in the [ADRs](../adr/README.md).

## Hexagonal backend

The domain (agent loop, conversations, validation policy, summaries) knows
only the ports. The adapters and the modules implement these ports; only
the composition roots assemble them: `cmd/assistant` for the desktop, and
`cmd/toolkit-gateway` for the Kleia toolkit gateway
([below](#kleia-toolkit-gateway), ADR 0084).

```mermaid
flowchart LR
  subgraph root["cmd/assistant (composition)"]
  end

  subgraph core["Core"]
    domain["internal/domain<br/>agent · conversation · policy · summary<br/>attachment"]
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier<br/>Questioner · Usage · WebSearch · Memory<br/>ToolRunHistory · NoteStore · AttachmentStore<br/>Embedder · KnowledgeIndex · KnowledgeFeed<br/>Incognito · ProcessRunner · BinaryLocator"]
    security["internal/command · internal/registry<br/>security core"]
  end

  subgraph impl["Implementations"]
    adapters["internal/adapters<br/>wails · sqlite · keyring · yamlconfig<br/>mcpclient<br/>notesfs · attachmentfs · imageconv<br/>docrouter · docling · pandoc · execrun · sandbox"]
    modules["internal/modules<br/>todo · notes · files · email · websearch · memory<br/>cli (program profiles) · bash<br/>subagent · providers (anthropic, openai)"]
  end

  domain --> ports
  security --> ports
  adapters -. implement .-> ports
  modules -. implement .-> ports
  root --> domain
  root --> adapters
  root --> modules
```

These boundaries are enforced by depguard in `.golangci.yml`:

| Packages | Cannot import |
| --- | --- |
| `internal/domain` | adapters, modules, Wails, `internal/gateway` |
| `internal/ports`, `internal/command`, `internal/registry`, `internal/fsguard`, `internal/appdirs`, `internal/errcode` | adapters, modules, Wails, `internal/gateway` |
| `internal/gateway` | adapters, modules, Wails, gRPC, Redis, `pkg/toolkitpb` |

A forbidden import fails `task lint`, and therefore CI.

## Local tools, remote model

The model executes nothing: it receives the list of tools and answers with a
call request. Each request goes through the security core before being
executed locally.

```mermaid
sequenceDiagram
  participant U as User
  participant A as Agent loop
  participant L as LLM port
  participant P as Policy
  participant C as Command
  U->>A: message
  loop until a text answer or the turn limit
    A->>L: history + available tools
    L-->>A: tool call request
    A->>P: automatic, to confirm or forbidden?
    P-->>A: decision (Approver if to confirm)
    A->>C: execution validated against the schema
    C-->>A: result (journaled)
  end
  A-->>U: answer
```

A call the user approved before it was made, in a native dialog or a
gesture of the same weight in Kleia's own window (exporting a conversation
in the save dialog, see "Conversation export"; the viewer's question about a
page's request, ADR 0088), carries `command.Invocation.UserApproved`: where
the rules would confirm it, `policy.Resolve` makes it automatic and marks
the resolution `UserApproved`, so it runs without the Approver, journaled
`approved` (with the chain `[{user, "user"}]` for an export; the viewer's
call has no chain); every other step applies, a forbidden call is still
refused, an escalated call (ADR 0088) still asks the Approver (the gesture
does not show the escalation's reason), a contaminated call with a side
effect still asks (the contamination rule of `policy.Resolve`, ADR 0005 and
ADR 0048), and no grant is used or saved
([ADR 0092](../adr/0092-calls-the-user-approved-beforehand.md)). Only an
adapter acting on the user's gesture sets it, never the agent path.

A turn that ends in an error (a model failure, a cancellation, the turn
limit) leaves a failure marker at the end of the history
([ADR 0089](../adr/0089-failed-turns-and-resume.md)): an assistant message
holding one `ports.TurnFailurePart{Code, Params}`, the code `agent.Failure`
gives the error, never human text. `session.Manager` appends it, in the same
save as the turn, once the user's message was added (a sub-agent never gets
one); SQLite stores it as the part `{"type":"failure"}`. The model never reads
it: `conversation.ForModel` drops the markers, and `summary.Context` and the
summary's transcript go through it. Resume (`ChatService.Resume` →
`session.Manager.Resume` → `agent.Agent.Resume`) needs a marker as the last
message, removes it in memory and runs the turns again on the history as it
stands, with a fresh budget of model calls and of tools per message; the run's
single save writes the removal, the new messages and any new marker. Tool
results already in the history are kept, so a tool that ran is not run again;
text streamed before the failure was never stored. A history whose last
message the model reads is the assistant's (`conversation.Resumable`) is
refused at once with `agent.not_resumable`, the stored conversation untouched.
A request (a message or a resume) takes the conversation's slot before it
loads the conversation: a second one is `agent.busy`, so a stale copy never
overwrites a save.

Edit and resend ([ADR 0090](../adr/0090-edit-and-resend.md)) restarts a
conversation from a message the user wrote: `ChatService.Edit(id, index,
text)` → `session.Manager.Edit` → `conversation.Rewind` → `agent.SendParts`.
The interface names the message by its stored position (`ChatMessage.Index`,
set by `Transcript` on every turn); a position that is not a message the user
wrote is `command.invalid_arguments`. Like Resume, Edit takes the slot first,
then loads the conversation. `conversation.Rewind` cuts the history before the
message in memory and returns its attachments, sent again with the new text and
checked again like a new message's; a summary covering a cut message is
dropped. The run's single save writes the cut and the new turn, with a failure
marker if it fails; an edited message the agent refuses saves nothing, so the
stored history is never left cut without its replacement. Nothing outside the
history is undone: the journal, artifacts, scratchpad and usage ledger keep
what the cut turns did, and a contaminated conversation stays so.

Forking ([ADR 0091](../adr/0091-forking-a-conversation.md)) copies a
conversation up to an answer of the model: `ConversationService.Fork(id,
index, title)` → `History.Fork` → `conversation.Fork`. The interface names the
answer by the stored position of its turn (`ChatMessage.Index`) and offers
the action where `ChatMessage.Forkable` says so; `conversation.ForkEnd`
accepts only an assistant turn ending on a final answer (text, no tool call,
no failure marker), anything else is `command.invalid_arguments`. The copy,
titled by the interface from a locale string, is saved in the store of its
source (an incognito conversation held in memory forks in memory), then the
source's own settings are copied into the same owner's settings store; if
that fails, the copy is deleted. It keeps the provider, the model, the
incognito flag and the contamination, whatever the fork point; the summary
only when it covers no message past the fork point. Nothing else is copied:
not the scratchpad, the staged code-run files, the usage ledger nor the
journal; "for this session" approvals stay with the source's id in the
security core. Attachments and artifacts are shared by reference: the copied
messages keep the blob ids, counted by the existing references, and the
tool results keep the artifact's path and id, whose record stays with the
conversation that wrote it. `artifact.update` does not check which
conversation owns a record, so changing a shared page from the copy changes
it in the original too (after the usual approval).

The policy is read per conversation (E26-3,
[ADR 0069](../adr/0069-conversation-settings-and-policy-resolution.md)).
In step 3 of `Execute`, the `Command` looks up the conversation's own rules
itself, through `ports.ConversationPermissions` (`command.Deps.Permissions`,
wired in `cmd/assistant` to `History.Permissions()`, which reads
`History.Settings()`), and resolves the call under
`Core.Policy().Within(rules)`: for each tool, the stricter
(`forbidden` > `confirm` > `auto`) of two independent longest matches, the
ceiling's (the user's current rules) and the
conversation's copy, the pattern reported being the stricter side's, the
conversation's on a tie. Both sides get the built-in defaults the ceiling
was built with (`policy.WithDefaults` keeps them), and the contamination
settings come from the ceiling only. A conversation can only restrict; a
tool forbidden by the ceiling stays forbidden; without a conversation id or
without settings of its own (`found` false), the ceiling alone applies; a
lookup error, or stored rules that no longer validate, refuse the call
(`StatusForbidden`, `command.conversation_settings_unavailable`, journaled).
The taint rule and once-only tools then apply as before. The listing takes
the conversation too: `registry.Tools(ctx, conv)` / `Offered(ctx, conv)`,
`Command.Forbidden(ctx, conv)` and `command.Allowed` (one lookup per
listing) leave out a tool forbidden there, and fall back to the ceiling if
the rules cannot be read (`Execute` still refuses the call). The agent loop
lists the tools of its conversation (`agent.Tools.Tools(ctx, conv)`); a
sub-agent's tools are those offered in the conversation it works for, and
each of its calls runs under that conversation's rules.

The user reads and changes these rules through
`wails.ConversationSettingsService` (`Get`, `SetPermissions`,
`ResetPermissions`, `SetInstructions`, `SetScope`, `Tools`,
`SetToolLevel`, `Scopes`), never through a tool. `Tools(id)` lists every
registered tool, forbidden ones included, with its module (the prefix
before the first dot), its level in the conversation, its level under the
user's current defaults (`defaultLevel`, built-ins included), whether the
two differ and the levels the user may choose (never looser than the
default), all computed by `policy.ToolLevels`; a conversation without
settings of its own follows the ceiling. `SetToolLevel(id, tool, level)`
adds or replaces the exact rule of one tool (`policy.WithRule`, starting
from a copy of the user's rules for a conversation without settings) and
goes through the same save check as `SetPermissions`. `Scopes()` lists the
named search scopes, the default one flagged.
`SetPermissions` runs the save check `policy.CheckWithin` against the
current ceiling and the registered tool names: a conversation rule that
would make one of them looser is refused with `settings.above_ceiling`
`{pattern, tool}` (a tool registered later is clamped at runtime anyway).
Every change is a read-modify-write that keeps the other fields; saving the
rules, or resetting them to a copy of the user's current rules, forgets the
conversation's session approvals (`Core.ForgetConversation`), while
`Core.SetPolicy` still forgets them all.

Between the policy and the approval, a handler that implements
`command.Preparer` completes its arguments (`email.send` fills in the only
enabled account), so the approval window shows what will really run; the
prepared arguments are revalidated against the schema. A forbidden tool is
never prepared. The preparation is read-only: settings and secrets, plus
at most one bounded lookup through a module's read port — a reply's
`email.send` reads the original's headers once, within
`email.ReplyLookupTimeout` (15 s), to write its threading
([ADR 0026](../adr/0026-reply-threading.md)). The second allowed lookup is
the calendar's: `calendar.update` and `calendar.delete` read the event
they apply to (an occurrence, or its series for `apply: series`) and the
account's calendars, once, within `calendar.LookupTimeout` (15 s), and fix
its account and version (the etag) in the prepared arguments; the write
sends that version as If-Match, so an event changed since is
`calendar.event_changed`, never overwritten
([ADR 0080](../adr/0080-calendar.md)). The one local read: `email.send`
with `attachments` checks each path through the files tools' guard
(`email.Deps.Guard` = `files.Deps.Guard`), stats it and hashes it, bounded
by the call's context, into the fixed argument `attachmentFiles`
(`{path, size, sha256}`); `Run` reads each file once after the approval
and sends it only if its size and hash are the ones approved
([ADR 0085](../adr/0085-email-attachments.md)). A tool may also restrict its
approvals to "once" (`Spec.OnceOnly`): no "for this session" grant ever
covers it ([ADR 0021](../adr/0021-tool-preparation.md)).

The preparation may also return details the window shows beside the
arguments (`Prepared.Details`, carried by `ApprovalRequest.Details`: the
sender address of an email draft, the original a reply answers); they are
neither run nor journaled. The user may edit the arguments before
approving: the edited ones are revalidated against the schema, and a tool
may declare top-level arguments the user cannot change (`Spec.Fixed`;
`email.send` fixes `account`, `inReplyTo`, `thread` and
`attachmentFiles`) — an
approval that changes one is refused with `invalid_args` and nothing runs.
When the tool ran with arguments that differ in value from the proposal,
the Command marks the result `Edited` and the model is told, with the
arguments the tool ran with ([ADR 0023](../adr/0023-edited-arguments-reported-to-the-model.md)),
minus the fixed ones its call did not hold, which `Prepare` filled in
([ADR 0026](../adr/0026-reply-threading.md)).

After the preparation and the targets, a handler that implements
`command.Escalator` may require the call to be confirmed one by one
([ADR 0088](../adr/0088-artifacts.md)): `Escalate` returns reasons as codes
(`Escalation.Reasons`, anything else becomes `command.invalid_escalation`)
and details for the window. Non-empty, the call is confirmed whatever the
rules, short of forbidden: no grant is consulted (session, one-shot,
dedicated), "once" is the only scope, and the answer is never saved as a
grant. The request carries the reasons (`ApprovalRequest.Escalations`, the
window states them in Kleia's words) and the details merged into
`Details`; the journal keeps the reasons (`JournalEntry.Escalations`,
column `escalations`), never the details. Arguments the user edited are
escalated again: still escalated, no grant is saved from the dialog.
`Escalate` is read-only and fast; an error is `invalid_args`, a panic a
failure, as for `Targets`.

The journal step records metadata only
([ADR 0025](../adr/0025-tool-warnings-in-the-journal.md)): `ArgsDigest` is
`sha256:` and the hex SHA-256 of the executed arguments in canonical JSON,
never their content, and a successful call keeps the warning codes its
handler returned (`command.Output.Warnings`, `<module>.<code>`; anything
else becomes `command.invalid_warning`). The core does not add the warnings
to the model's text: the handler's own result tells it.

The email module reads through `email.Mailbox` (`List`, `Search`, `Get`,
and `Headers`, what a reply needs of its original: sender, subject, date
and ids, never the body), which never changes the server, sends through
`email.Sender`, and saves the copy of what it sent
through `email.SentFolder`, the only port that writes to a mailbox
([ADR 0024](../adr/0024-sent-copy.md)). Every outgoing message is
rendered once by `email/compose` (`compose.Render`: the message as sent,
its copy with the `Bcc` header, and its `Message-ID`; `multipart/mixed`
with its attachments in base64, one boundary for both), shared by the
sending adapters; `email.Receipt.Copy` is that copy. SMTP submits the
message without `Bcc`, its recipients in the envelope; the Gmail and the
Outlook adapters submit the copy, because their API takes the recipients
from the headers and removes `Bcc` before delivery (Gmail through its
multipart upload endpoint). Every kind sends attachments
([ADR 0085](../adr/0085-email-attachments.md)): Outlook in its one
`sendMail` request, capped at 3 MiB (`email.MaxSendMailRequest`, checked
before the approval from the files' sizes and again on the real request;
the approval tells the account's limit on the encoded attachments in the
detail `attachmentsLimit`, derived from it for Outlook);
the mail apps from private copies `mailapp` stages in
`appdirs.Dirs.Outgoing`, a protected zone, deleted once the app no longer
needs them.
`email.send` saves it
after a successful send, within `min(20 s, tool deadline − 2 s)`, unless
the account's `smtp.savesSentCopy` says the server keeps its own; a failed
copy keeps the call a success, tells the model `sentCopy: failed` with the
reason, and journals `email.sent_copy_failed`.

An account kind maps to its adapters in `email.Deps`, by kind:
`imap_smtp` reads with the IMAP adapter and sends with the SMTP one;
`gmail` does both through the Gmail REST API (`email/gmail`), with no copy
saved, since Gmail files what it sends. A Gmail account carries
`email.Account.OAuth` (its client ID and the keychain references of its
client secret and refresh token): `internal/oauth` signs it in in the
system browser (loopback redirect, PKCE) and hands out its access tokens,
cached in memory by `cmd/assistant`'s one `oauth.Cache`, shared by every
module, renewed with the refresh token read from the keychain on every
call, a replaced one written back
([ADR 0027](../adr/0027-oauth-sign-in-for-mail-providers.md)). The package
belongs to no module ([ADR 0080](../adr/0080-calendar.md)): each module
passes the scopes it asks (`gmail.Scopes`, `outlook.Scopes`) and maps its
sentinel errors to its own codes (`email.FromOAuth` for the email ones).
`outlook` does both through Microsoft Graph v1.0 (`email/outlook`), with no
copy saved either, since Exchange files what it sends in Sent Items: a
public client of the user's own Microsoft Entra app (a client ID and a
tenant, `common` by default, no client secret), signed in by the same
`internal/oauth` on the Microsoft identity platform (`oauth.Microsoft`,
loopback redirect to `localhost`), which rotates the refresh token on
every renewal. Every Graph request asks for immutable ids; a message is
read as HTML, its text derived with `email.HTMLText`; a reply is given to
`sendMail` as MIME, the only form that keeps `In-Reply-To` and
`References`. Graph gives the 100 matches of a text search it ranks
first by relevance, sorted newest first by the adapter, and cannot search
by read state: an unread-only search keeps the unread messages among the
100 most recent matches. The adapter says whenever Graph gave all 100
through `email.LimitedSearch`;
`email.search` then lists the account in its result's `limits`
(`[{account, searchedRecent}]`).
`apple_mail` does both through Apple Mail (`email/mailapp`,
[ADR 0029](../adr/0029-mail-app-automation.md)), with no copy saved: Mail
files what it sends. An account carries `email.Account.App`, the id Mail
gives the account, and no secret. The adapter reaches the app through a
`mailapp.Bridge` that runs a closed set of scripts embedded in the binary,
given their arguments as one JSON document, never as script text:
`mailapp.OSAScript` runs the JXA scripts with `/usr/bin/osascript`, the
JSON as one argument of the command line. The runners themselves are
shared with the other modules that drive an installed app:
`internal/appscript` (`appscript.Bridge.Run(ctx, script, in, out)` over
the scripts of the caller's `embed.FS`, a code as `*appscript.Error`,
each module mapping the codes to its own sentinels). A kind is the set of its
scripts on one JSON contract and the form of its message ids.
`outlook_classic` does the same through classic Outlook on Windows, its
COM object model driven by PowerShell scripts (`scripts/outlook/*.ps1`):
`mailapp.PowerShell` runs `powershell.exe -NoProfile -NonInteractive
-ExecutionPolicy Bypass -File <private copy>` from the Windows directory
the system gives (never `PATH`), without a console window, the JSON on its
standard input. The account is stored by the StoreID of its delivery
store (hexadecimal, up to 4096 digits: that of a data file holds its
path), a message id is its EntryID (`{e}`), a search restricts the inbox
with a DASL filter whose values are quoted literals, a reply goes through
`MailItem.Reply()` to the original found by `PR_INTERNET_MESSAGE_ID`.
`mailapp.Detect` tells which kinds are available on this computer, from
the OS and where the app is installed (Mail.app), or its COM class
registered (`HKCR\Outlook.Application\CLSID`, read with
`golang.org/x/sys/windows/registry` in `appscript`'s only Windows file),
without asking the app; `cmd/assistant`
gives it to `email.Deps.Available`, the settings offer only the kinds
available for a new account (`AccountKindView.Available`), and an account
of a kind not available fails with `email.app_unavailable`. A search scans
the 500 most recent messages of the mailbox and says so through
`email.LimitedSearch` when the mailbox holds more; a reply goes through the
app's own reply to the original found by its Message-ID; a permission
refused by macOS or in Outlook's programmatic-access warning, the app gone
and the account removed from the app have their own codes (`email.automation_denied`, `email.app_unavailable`,
`email.app_account_missing`).

The security core governs the tool calls the model initiates. A module's
panel is the user's own act: it reads through the module's use case
(`email.Inbox` for the Emails panel, bound as `wails.EmailService`;
`calendar.Agenda` for the Calendar panel, bound as
`wails.CalendarService.Events`; `contacts.Directory` for the Contacts
panel, bound as `wails.ContactsService.Sources`, `List` and `Get`), outside
the security core — no policy, no journal, no contamination of a
conversation. The email HTML it shows is rendered sandboxed
([ADR 0022](../adr/0022-untrusted-email-html.md)). The Calendar panel shows
the next 7 days of every enabled source, its window, clock and zone the
backend's (`calendar.Deps.Now`, `Deps.Zone`), never the browser's; an
event's title, location and calendar name come as plain one-line text
(`calendar.PlainText`, the ADR 0026 rule), without description or
attendees, and an account that fails is a code beside the others' events.
The Contacts panel lists at most 200 contacts of every enabled source (an
account, a group reference, a text), with the groups of the accounts read,
and opens one contact's card; every field comes as plain one-line text
(`contacts.PlainText`), never the contact's notes, and an account that
fails is a code beside the others' contacts (ADR 0081, § The contacts
panel).

The calendar module (`internal/modules/calendar`,
[ADR 0080](../adr/0080-calendar.md)) has the same shape: a module-level
port, `calendar.Calendar` to read and `calendar.Editor` to write, each
from its own factory in `calendar.Deps` by account kind. The kinds
`google` (`calendar/google`, Calendar API v3) and `microsoft`
(`calendar/graph`, Microsoft Graph) are the calendars of the connected
Gmail and Outlook accounts, turned on in Settings › Calendar
(`wails.CalendarService`): each is an account of the calendar module, with
its own sign-in asking the calendar scopes only and its own refresh
token; the email account and its token are never written. The candidates
come from `calendar.Deps.Connected`, built by `cmd/assistant` from the
email settings (`email.OAuthAccounts`): the calendar module never imports
the email module. `calendar/ical` parses iCalendar events and expands
their occurrences locally, for the sources that need it.
The kinds `apple_calendar` and `outlook_classic` (`calendar/calapp`,
ADR 0080 § Installed apps) reach the Calendar app of macOS and classic
Outlook through the same `appscript` runners, with their own closed
scripts (`calapp.Bridge`, one JSON contract for both apps). Calendar's
dictionary has no accounts: the account is the app. It gives a recurring
event as its series, queried with `whose` on the window and expanded by
the adapter with `rrule-go` in the user's zone; one occurrence alone
cannot be written there (`calendar.read_only`), the series can. Outlook
expands with `Items.Restrict` and `IncludeRecurrences`, and writes one
occurrence as an exception (`GetOccurrence`). `calapp.Wire` fills
`calendar.Deps` for a kind; `calapp.Detect` gives `Deps.Available`
without asking the app, and an account of an app not available is
`calendar.app_unavailable` before any script runs. A refused permission
and an account removed from the app are `calendar.automation_denied` and
`calendar.app_account_missing`; `calapptest` fakes both apps for the
tests.

The kinds a user adds by hand are `caldav` (`calendar/caldav`, on
go-webdav: HTTPS only, RFC 6764 discovery, writes with If-Match) and `ics`
(`calendar/ics`: a file or a folder, read-only, checked by `fsguard`
against the allowed folders at save and on every read, read again on every
call). The settings check an account at save through
`module.AccountChecker` (`calendar.Deps.Check`), before anything is
written.

The calendar tools (`calendar.Tools`: `calendar.list`, `calendar.search`,
`calendar.read`, `calendar.create`, `calendar.update`, `calendar.delete`)
and the agenda panel read through one use case, `calendar.Agenda`: it
fans out over the enabled accounts through `Deps.Open`, checks the stamp
of a reference (ADR 0019), reads the occurrences of a window (by default
the start of today to 7 days later in the user's zone, at most 92 days and
200 events, a cut reported in `Page.Truncated`), applies one
`calendar.MatchText` whatever the source, and reports an account that
fails by its code. The clock and the zone are `Deps.Now` and `Deps.Zone`,
never `time.Local`; the outputs echo the window, `now` and the zone. The
reads run without approval and their results taint the conversation as
the source `calendar` (`ports.SourceCalendar`). The writes ask every time
(`OnceOnly`); a kind without an editor, or a read-only calendar of an
update or a delete, is refused with `calendar.read_only` before the
approval. Their approval view (`calendar`) shows the event the
preparation read, and says plainly when a write applies to the whole
series. A new source needs no tool change: only its factories.

The contacts module (`internal/modules/contacts`,
[ADR 0081](../adr/0081-contacts.md)) is the calendar's twin: a
module-level port, `contacts.ContactBook` (groups, a listing with a group,
a text and a limit, one contact) and `contacts.ContactEditor` (create,
update with the version read), each from its own factory in
`contacts.Deps` by account kind. A kind declares itself from a file of its
own (`contacts.RegisterKind`, `kinds_oauth.go`). The kinds `google`
(`contacts/google`, People API: "My contacts" and the user's contact
groups) and `microsoft` (`contacts/graph`, Microsoft Graph: the contacts
of the default folder and of the folders under it, with immutable ids)
are the contacts of the connected Gmail and Outlook accounts, turned on in
Settings › Contacts (`wails.ContactsService`), with their own sign-in
asking the contacts scopes only and their own refresh token, the
candidates from `contacts.Deps.Connected`. Search is a listing with a
text: every adapter lists (at most 5000 contacts) and filters with one
`contacts.MatchText` (accents and case ignored on the names, the
organization and the addresses; digits only on the phone numbers). A
write never overwrites a contact changed since it was read: Google's etag
and Graph's change key are checked on a read before the write, which
sends them again. Both modules' OAuth adapters share one JSON client,
`oauth/restapi`, each classifying its failures into its own sentinels
(`calendar/calhttp`, `contacts/conthttp`); the switches of Settings ›
Calendar and Settings › Contacts share one implementation in the Wails
adapter.
The kinds `apple_contacts` and `outlook_classic` (`contacts/contactsapp`,
ADR 0081 § Installed apps) read the Contacts app of macOS and classic
Outlook through the `appscript` runners, with their own closed scripts
(`contactsapp.Bridge`, one JSON contract for both apps, every property
of every person read in one Apple event each on Contacts). Both are
read-only: `contactsapp.Wire` fills `Deps.Open`, `Deps.Connect` and
`Deps.Available` but no `Deps.OpenEditor`, so a write is
`contacts.read_only` before any script runs. Contacts' groups are its
top-level groups; Outlook's are the contact folders under the default one,
as with Graph. `contactsapp.Detect` gives `Deps.Available` without asking
the app; a refused permission, the app gone and an account removed from
Outlook are `contacts.automation_denied`, `contacts.app_unavailable` and
`contacts.app_account_missing`; `contactsapptest` fakes both apps for the
tests.

The contacts kinds a user adds by hand are `carddav` (`contacts/carddav`,
on go-webdav: HTTPS only, RFC 6764 discovery, one address book chosen at
connect, writes with If-Match on the ETag, `carddavtest` faking a server)
and `vcf` (`contacts/vcf`: a file or a folder, read-only, checked by
`fsguard` against the allowed folders at save and on every read, read
again on every call). Both map vCard 3.0 and 4.0 with one package,
`contacts/vcard` (CATEGORIES and Apple group cards as groups; a new card
in 4.0, an updated one keeping its version and the properties the patch
does not name). The settings check an account at save through
`contacts.Deps.Check`, as the calendar's do.

The contacts tools (`contacts.Tools`: `contacts.list`, `contacts.search`,
`contacts.read`, `contacts.create`, `contacts.update`) read through one use
case, `contacts.Directory`: it fans out over the enabled accounts through
`Deps.Open`, checks the stamp of a reference (ADR 0019), merges the
answers by name and cuts them to the tool's limit (200 for a listing, 50
for a search, the cut reported in the output's `limits`); an account that
fails is reported by its code. The reads run without approval and their
results taint the conversation as the source `contacts`
(`ports.SourceContacts`). The writes are confirmed and not `OnceOnly`: a
creation fills in the account named, or the only enabled one that can be
written (`contacts.account_required` otherwise); an update reads the
contact once, within `contacts.LookupTimeout` (15 s), and fixes its
account and version in the prepared arguments, so a contact changed since
is `contacts.contact_changed`, never overwritten. A kind without an editor
is refused with `contacts.read_only` before the approval. Their approval
view (`contacts`) names the contact as read, its account and the fields
set. `Directory.Addresses` and `Directory.GroupAddresses` turn a contact or
a group reference into its email addresses, for the scope rules that name
one.

Contacts reach the semantic search as `contact` sources (E28-6, ADR 0081 §
Indexing and scope rules). `contacts.Feed` is a `ports.KnowledgeFeed`
wired among the indexer's feeds in `cmd/assistant`: each pass lists every
contact of each account a contact source names (one `Directory` read, at
most `contacts.MaxRead`), keeps those its `group` rules keep
(`scope.KeepsContact`, on the group references), and hands one item per
contact, its text `contacts.IndexText` (names, organization, job title,
emails, phones, addresses, notes), its metadata the account and its group
references (in `KnowledgeMeta.Folders`, which a `group` rule filters on at
search time), and a fingerprint of that text and those groups: list and
diff, no cursor, as for the mail. A search that returns a contact passage
raises `command.Output.Sources` with `contacts`, so the result taints the
conversation unless the user ignores both `knowledge` and `contacts`. The
email rules on `contact` and `contact_group` are resolved by
`knowledge.ContactRules` over a `knowledge.ContactResolver`, which
`cmd/assistant` implements over `contacts.Directory` (the knowledge module
never imports the contacts module): the indexer resolves them again at
the start of every email listing (`Refresh`) and hands the email feed
sources whose rules are plain `sender` rules (`scope.WithContacts`); the
search applies what the last pass resolved (`Scope`). A rule that does
not resolve stands for a sender no mail has when included, for nothing
when excluded, and the pass reports it as a `knowledge.Failure` with
`knowledge.contact_unresolved`. The settings read the contacts accounts,
groups and contacts through `wails.KnowledgeService` (`ContactAccounts`,
`ContactGroups`, `ContactLookup`, `ContactLabels`), over the same
directory.

See [Agent loop](../design/specifications.md#agent-loop)
and [ADR 0005 – Command model](../adr/0005-command-model.md).

## Provider choice per capability

[ADR 0057](../adr/0057-provider-choice-per-capability.md) decides the rule
the capabilities besides the conversation model — `transcription`,
`document_analysis`, `embedding`, `vector_store` — adopt as epic E38
lands. Kleia ships no runtime for the first three: the user picks a
provider per capability (`ports.CapabilityChoice`), the Kleia toolkit
being preselected by the setup wizard, and a capability with no provider
answers `<capability>.not_configured`. The local SQLite index stays the
default vector store. A model provider is an entry of the settings'
providers; a service that serves no model (docling-serve) is an
endpoint in its capability's settings; the Kleia toolkit is one address,
trust flag and key of its own (`Settings.Toolkit`, ADRs 0065 and 0084),
shared by every capability that names `kleia_toolkit` and reached through
its gateway ([below](#kleia-toolkit-gateway)), never as a model provider.
Content sent to a host other than loopback, and not marked `trusted`,
asks a consent once, stored with the choice; a failing provider returns
its error, never a silent fallback; incognito keeps the chosen providers
but never writes to a remote store. Documents have one reader, the Kleia
toolkit (ADR 0086), for the types `pdf`, `image`, `office` and `ebook`;
by default nothing reads them (Kleia embeds no reader since E38-18, which
removed anydoc) until the wizard or the settings choose the toolkit. Transcription has
no embedded runtime any more (E38-16): with no provider chosen it is
`transcription.not_configured`. E38-17 removed the embedded llama-server:
the embedder is always a chosen provider.

## Files module

`internal/modules/files` provides `files.search` (by name and/or content),
`files.read` (a text file, or a PDF / Office / image document converted
through the document analysis router like an attachment —
`attachment.ReadDocument` over `files.Deps.Extractor`, within the attachment
size limit, its failures re-coded `files.document_*` —, capped; another
binary refused, and the preview stays text-only), `files.create`,
`files.move` and `files.delete`. Every path goes through
`internal/fsguard`, built on each call from the allowed folders of the
current settings and the artifacts folder (`ports.Settings.Folders`, last,
so a relative path stays relative to the user's first folder) plus the
protected zones of `appdirs.Dirs.Protected()`: a
change in the settings applies at once. The search never descends into a
protected zone and never follows a symbolic link to a folder.

The write tools check every path with `fsguard.Write`, which also refuses a
folder that contains a protected zone; a move checks both ends. A file is
written to a temporary file of the same folder, synced, then renamed, so it
is never half-written. A move or a deletion applies to the entry the path
names (a link itself, not its target) and never to an allowed folder itself.
`files.delete` removes files and empty folders only, after checking every
path (all or nothing), and declares the `files` view of the validation
dialog. The module's default levels (`files.Defaults()`: deletion "to
confirm", the rest automatic) are added by `corePolicy` in `cmd/assistant`
under the user's rules, which win. With conversation settings (E26-3),
the policy `corePolicy` builds remembers these defaults and `Policy.Within`
gives them to the conversation's side too, so the built-in defaults apply
in a conversation with its own rules as well
([ADR 0069](../adr/0069-conversation-settings-and-policy-resolution.md)).

A downloaded file (macOS `com.apple.quarantine`, Windows `Zone.Identifier`,
Linux `user.xdg.origin.url`, or a file under the user's Downloads folder) is
external content: the tool sets `Output.External` and the `Command` marks the
result untrusted ([ADR 0012](../adr/0012-handler-raises-untrusted-mark.md)).

## Artifacts

[ADR 0088](../adr/0088-artifacts.md). `internal/modules/artifact` provides
`artifact.create` (`name`, `content`, optional `folder`): a web page written
to the artifacts folder (`ports.Settings.ArtifactsFolder`, default `Kleia`
in the Documents folder, `appdirs.ArtifactsFolder`, created on first use) or
another allowed folder, through the files module's guard
(`files.CheckAccess`, `fsguard.Write`) and atomic write (`files.WriteAtomic`).
The pure rules live in `internal/domain/artifact`: the kind from the
extension, the free name (`report (2).html`, claimed by an `O_EXCL`
creation then replaced by the renamed temporary file) and
`ExternalReference`, which parses the page (`x/net/html`) for a resource
loaded from `http:`, `https:` or `//` and refuses the call with
`artifact.external_reference` before anything is written. A
`SideEffect`/`Trusted` command, automatic by default (`artifact.Defaults`),
a `Targeter` of folders; the journal keeps the path, kind, size and SHA-256,
never the content. It is an `Escalator`: in a contaminated conversation, a
page that holds script (`artifact.Scripts`: a `script` element, an `on*`
handler, a `javascript:` address in `href`, `src`, `action`, `formaction`
or `xlink:href`, a frame's `srcdoc` read as a page) escalates with
`artifact.page_has_script` and `artifact.conversation_contaminated`, and
the detail `script` names what was found.

`artifact.update` (`artifact`: the record's id or the file's absolute path;
exactly one of `replace` `{old, new}` and `content`; optional `beside`)
changes a page in place. The passage is matched against the file as it is
on disk now (`artifact.ReplacePassage`): absent, `artifact.passage_not_found`;
found more than once, `artifact.passage_ambiguous` (param `count`). The
result is checked like a new page (`artifact.external_reference`), written
with `files.WriteAtomic`, and the record follows it
(`ports.ArtifactStore.UpdateArtifact`: hash, update time, the `contaminated`
mark OR-ed); a missing file is `artifact.file_missing`, an unknown id or path
`artifact.not_found`, another kind `artifact.unsupported_kind`. The journal
adds `previous_hash`, the hash of the file replaced. Same effects, defaults
and `Targeter` (the file's folder) as `artifact.create`. Its `Escalate`
compares the file's SHA-256 with the record's hash: a mismatch escalates
with `artifact.edited_outside` and the detail `file` (the base name); in a
contaminated conversation, a result that holds script adds the two reasons
above. With `beside: true` (the dialog's "write a new page beside it", an
edited argument) the result is written as a new page next to the file
(suffix naming, new record, the card data without `changed`), the file
untouched, and the edited-outside reason no longer applies. In incognito no
record is read or written: an absolute path to a page inside the allowed
folders is changed with no guard. After a change in place, `Deps.Changed`
receives the path; the desktop emits it as `wails.ArtifactChangedEvent`
(`artifacts:changed`).

The record (`ports.Artifact`: id, path, kind, conversation, hash,
contaminated, times) is kept by `ports.ArtifactStore`, the `artifacts`
table of `kleia.db` (migration 15). It has no foreign key to
`conversations`, since a first message's tool call may run before its
conversation is saved; `sqlite.Store.Delete` removes a conversation's
records in its transaction, never the files. In incognito no record is
kept (the card's `id` is empty).

The card (`frontend/src/features/artifacts`, registered as the
`artifact.create` result view; `artifact.update` renders a one-line
"*name* changed" with View instead, or the card of a page written beside)
asks `wails.ArtifactService` for the file's
status, opens it (`FileOpener`), shows it in the file manager
(`Desktop.FileManager`), and asks a view token for a page inside the
allowed folders. `wails.ArtifactViewHandler`, mounted by
`wails.AssetMiddleware` next to the attachments, serves
`GET|HEAD /artifact-view/<token>`, reading the file at each request, with
`Content-Security-Policy: wails.ArtifactViewPolicy`, `nosniff` and
`no-store`; an unknown token is a 404. The viewer's frame
(`shared/sandbox/SandboxedPage`) loads that route with
`sandbox="allow-scripts"` and no referrer, never `srcdoc`. On
`artifacts:changed` for its path, the card asks the status again and shows
the new size, and an open viewer remounts its frame, which reads the file
again.

A page reads data through a brokered request (F7-5). The page posts
`{kleia: "fetch", id, url}` to its parent; `SandboxedPage` hears only its own
frame's window (`event.source`) and that one type, with string `id` and
`url` of bounded length, and posts `{kleia: "fetch-result", id, ...}` back
with target `*` (an opaque origin). The viewer (`PageViewer`,
`usePageRequests`) opens a session when it opens
(`ArtifactService.OpenSession`: the file's SHA-256 and its origin, `clean`,
`contaminated`, or `unknown` without a record or with a hash mismatch) and
asks `ArtifactService.Fetch(session, url)`. The service first resolves
`artifact.fetch` on the user's rules with the host as target
(`policy.LevelOf`, the core's function): forbidden is
`artifact.fetch_forbidden`, asked about never. A host whose registrable
domain (`policy.RegistrableDomain`, eTLD+1 from
`golang.org/x/net/publicsuffix`) this opening allowed, or, for a clean page,
that an allow rule bounded by `domains` covers, is read; any other is
`artifact.fetch_refused` with `ask` (the host) and `domain`. The viewer then
asks: "Allow this time", "Allow `<domain>`, don't ask again" (a clean page
only) or "Refuse", calls `ApproveDomain(session, host, "once"|"always")` and
retries. "Always" adds the domain to the user's `artifact.fetch` rule (level
auto, `constraints.domains`, its Outside kept) or creates one at auto, and
saves the settings through the settings service (`wails.UpdateSettings`: the
read, the change and the save under its lock, the policy applied at once).
It is never offered, and refused, when the rule the call resolves under is
not auto, or for a host with no registrable domain: it never loosens a
rule. The service decides on the policy the core resolves the call under,
for the page's conversation (`command.Core.PolicyFor`: the user's rules
within the conversation's). Hosts are compared in ASCII
(`policy.ASCIIHost`, IDNA lookup to punycode) before the Public Suffix List
is read, in `ParseFetchURL`, `RegistrableDomain` and the domains matching. Above
the page, `Domains(session)` lists the rule's domains (scope `rule`, a clean
page only) and this opening's (`once`); `RevokeDomain(session, domain)`
forgets both. Migration 17 drops F7-5's `artifact_hosts`. An opening makes
50 requests at most (`wails.FetchesPerSession`).

The request itself is `artifact.fetch` (`artifact.NewFetch`): a
`SideEffect`, `Untrusted` command (`web_page` source), automatic by default,
wrapped by the core but never registered in the model's registry; the
composition root hands the wrapped `Command` to the service, and adds its
kinds (`domains`, `command.Targeter`) to those Settings › Permissions reads.
The service invokes it in the record's conversation, never marked
contaminated and with `Invocation.UserApproved`: the consent is the viewer's
question, and a second approval in the thread would ask again about the
same request. So, where the rules would confirm it (any rule, a catch-all
included, inside or outside its constraints), `policy.Resolve` makes the
call auto, journaled `approved`; besides it, only the conversation export
sets the flag (ADR 0092). A user rule `forbidden`, or a
forbidden outside, refuses it (`artifact.fetch_forbidden`). One `GET`, `http` or `https`, with only
`Accept` and `User-Agent`, no stored credential and no cookie jar; the
response is capped at 5 MiB (`artifact.fetch_too_large`) and 20 s
(`artifact.fetch_timeout`); a text response (`text/*`, JSON, XML,
JavaScript, valid UTF-8) is passed as text, any other in base64. The journal
keeps the host, status and size, never the body. The client is
`internal/netguard` (standard library only), shared with the page reader of
`websearch.fetch`: no proxy, a literal local host refused, every resolved
address checked public before the dial, which connects to the checked
address, on every redirect (`artifact.fetch_blocked`).

A file's origin is decided in one place, `artifact.OriginOf` in
`internal/domain/artifact` (not an artifact, clean, contaminated, or
unknown: an unreadable record or a hash mismatch); the viewer's
`OpenSession` and `ports.ArtifactOrigins` both read it. Reading an
artifact back (F7-6) goes through `ports.ArtifactOrigins`, implemented by
`artifact.NewOrigins` in
`internal/domain/artifact` over `ArtifactStore.ArtifactByPath` (the latest
record of the path). The store is asked first and the content is read
lazily (`content func() ([]byte, error)`): a file with no record is not
concerned and costs no read; a record marked contaminated contaminates
without a read; otherwise a hash that differs from the SHA-256 of the
file's content (changed outside Kleia: unknown origin) contaminates; a
record or a content that cannot be read contaminates too (fail closed).
`files.read` (text files and documents) and `files.search` (content
snippets) ask it (`files.Deps.Origins`) with the file's resolved path;
`files.read` reads a recorded file again, whole, up to the attachment size
limit (a larger file cannot match its record). They raise `ports.SourceArtifact` in `Output.Sources`. That source
is not in `ports.TaintSources`: the settings do not list it, the
configuration file refuses it as an ignored source, and
`policy.Policy.Contaminates` returns true for it whatever the ignored
sources and the exceptions, so a user who spares downloaded files
(`downloaded_file`, the files tools' declared source) does not spare
artifacts. The files the user picks or drops are asked at registration
(`wails.WithArtifactOrigins`, with the resolved source path and the bytes
read); the ids of the contaminating ones are kept by the `ChatService`, and
`Send` sets `ports.AttachmentRef.External`, on which `session.Manager`
marks the conversation contaminated before the model reads the message
(emitting `agent.Contaminated`); the mark is saved with the conversation,
in `kleia.db` or, in incognito, in memory. Bytes the interface hands in (a
paste) have no path and are not concerned. No tool, binding or setting
marks an artifact trusted.

## Tasks module

`internal/modules/todo` provides `tasks.add`, `tasks.list`, `tasks.update`,
`tasks.complete` and `tasks.delete`. The tasks live in one Markdown file,
`tasks.md` in `appdirs.Dirs.Data` (the composition root passes the path in
`todo.Deps`), readable and editable by hand, one task per line:
`- [ ] Title <!-- id=t7 due=2026-11-30 priority=high -->` (`[x]` when done;
`due` omitted when absent, `priority` when normal; unknown keys kept). Lines
that are not tasks are kept verbatim and in place; a hand-written task line
without the comment gets a fresh id. The comment is the last one of the
line, so a title may contain `<!--`.

Nothing else is stored: every operation rereads the file (a hand edit is
always seen), under a mutex shared by the five tools, and a change writes the
whole file through a temporary file of the same folder, synced, then renamed
(the module's own helper: modules do not import each other). Ids are `t<n>`,
the next one being the highest of the file plus one, so deleting the task of
the highest id lets it be reused. `tasks.list` is read-only, the others have
side effects; all are trusted, and `todo.Defaults()` makes them automatic
under the user's rules (a tainted conversation still asks, in the core).
`Output.Data` is a `todo.Task`, `{tasks: []Task}` for the list and `{id}` for
a deletion.

The tools and the tasks view of the interface share one `todo.Store`
(validation included), created by the composition root:
`store.Handlers()` are the tools, `TasksService` (`internal/adapters/wails`:
`List(status)`, `Add(Draft)`, `SetDone(id, done)`, `Update(id, Patch)`,
`Delete(id)`) is the view. A click is a direct action of the user: no agent,
no `Command`, no journal. Its refusals are error codes (`tasks.not_found`,
`tasks.invalid`). After every successful write, by a tool or by the view,
the store calls `todo.Deps.Changed`, which the composition root turns into
the `tasks:changed` event: every mounted tasks view refetches, and also when
the window gets the focus back (a hand edit of the file).

The interface previews a file the user clicks through `FilesService.Preview`
(`internal/adapters/wails`), built on the module's `files.Deps.Preview`: the
same guard and size cap as `files.read`, text only. It is a direct action of
the user, outside the agent loop: nothing reaches the model and nothing is
journaled. Its refusals are error codes (`files.no_folder`,
`files.outside_folders`, `files.protected_zone`, `files.not_found`,
`files.not_text`).

Before it, the side panel asks `FilesService.View(path)` what the file is,
through the same guard (read) and for a regular file only, with the same
refusal codes: `page` by its name (`.html`, `.htm`, opened in the artifact
page viewer: the shell renders the artifacts feature's `PageFileViewer`,
which asks `ArtifactService.ViewToken` itself; the files feature never
imports it), `image` or `pdf` by the bytes `attachment.Detect` sniffs
(within `wails.MaxFileViewBytes`, 50 MiB), `text` when the preview reads it,
`other` for anything else. An image or a PDF gets a token (24 random bytes,
in memory for the session, the same path keeping its token, in
`wails.FileViews`); `wails.FileViewHandler`, mounted by
`wails.AssetMiddleware` next to the attachments and the artifact viewer
(in-process, no network listener), serves `GET|HEAD /file-view/<token>`. At
each request it checks the path again through the guard (the folders may
have narrowed), reads it and detects it again: an unknown token, a refused
or missing path, or a file that is no longer an image or a PDF within the
cap is a 404; nothing else is ever served. The answer carries the detected
media type, `nosniff`, `no-store` (the file can change) and
`Content-Security-Policy: default-src 'none'`, plus `sandbox` for an image
(a PDF is left to WebKit's own PDF view, in a frame of the panel). An
`other` file is opened at once in its default application by
`FilesService.Open`; `FilesService.ShowInFolder` shows a file in the file
manager. Both go through the guard and use the opener and file manager the
artifact cards use. `Open` opens only a name whose extension is a
document's, an image's, an audio or a video's (the extensions an attachment
keeps, `typeExtensions`): a script, a program or a link is
`files.not_openable`, and can only be shown in its folder.

The Files tab of the conversation panel lists the files of a conversation
through `FilesService.ConversationFiles(id)`, built on the module's
`files.Deps.ConversationFiles`: derived from the stored messages (loaded from
the history store, incognito conversations included), no table of its own.
The files are the paths written by the successful `files.create` calls and
the destinations of the successful `files.move` calls, read from the
result's data (the resolved path the tool ran with, an edited approval
included), newest first and once each (`{path, exists, at}`). `exists` is a
read-only check through the guard of the current settings: a path removed,
moved away by a later call, or outside the allowed folders now is reported
missing, nothing more. The attachments are those of the user messages,
newest first and once per id (`{id, name, type, size}`). An unknown
conversation is `conversation.not_found`.

## Notes module

`internal/modules/notes` provides `notes.create` (`title`, `content`),
`notes.read` (`id`), `notes.update` (`id`, `title?`, and `content` to
replace the body or `append` to add a paragraph, not both), `notes.search`
(`query`, `limit`) and `notes.list` (`limit`, most recently updated first).
The tools depend on the `ports.NoteStore` port only (`Create`, `Get`,
`Update`, `List`, `Search`; domain types `ports.Note` and `ports.NoteHit`;
refusals `ports.ErrNoteNotFound` and `ports.ErrNoteInvalid`, the latter
turned into `command.ErrInvalidArgs`, and `ports.ErrNoteConflict` for a
conditional update, see below): an encrypted store or a notes app of
the system is another adapter, and no tool changes. Reads are `ReadOnly`,
writes `SideEffect`, all `Trusted`; `notes.Defaults()` makes them automatic
under the user's rules (a tainted conversation still asks, in the core).
`Output.Data` is a `notes.Summary` (`id`, `title`, `created`, `updated`)
for a write, a `notes.Note` (summary plus `body`) for a read,
`{notes: []Summary}` for the list and `{hits: []Hit}` (summary plus
`snippet`) for a search. `notes.Deps.Changed` is called after every
successful write.

The tools and the notes view of the interface share one `NoteStore`,
created by the composition root. `NotesService` (`internal/adapters/wails`:
`List()`, `Search(query)`, `Get(id)`, `Create(title, body)`,
`Update(id, title?, body?, base)`) is the view; it returns the module's
data types (`notes.Summary`, `notes.Note`, `notes.Hit`). Opening or saving
a note is a direct action of the user: no agent, no `Command`, no journal.
Its refusals are error codes (`notes.not_found` with the `id`,
`notes.invalid`, `notes.conflict` with the `id`). After every successful
write, by a tool or by the view, the composition root emits `notes:changed`:
every mounted notes view refetches, and also when the window gets the focus
back (a hand edit of a file).

A save of the editor is conditional: `base` is the `updated` date of the
note the editor loaded, passed to the store as `ports.NoteUpdate.IfUpdated`.
The store compares it with the note's current date and writes in the same
step, under its mutex; a different date is `ports.ErrNoteConflict` and
nothing is written. The tools never set it. For a date to name one version
of a note, every write gives the note a later `updated` than it had: now, or
one second after the previous date when now is not after it (the dates have
whole seconds). A hand edit that leaves the `updated` line alone is not
detected.

The first adapter, `internal/adapters/notesfs`, keeps one Markdown file per
note in `notes/` under `appdirs.Dirs.Data` (a protected zone of the files
module). A file is a YAML front matter (`id`, `title`, `created`,
`updated`, RFC 3339) then the body, byte for byte; other front matter keys
are kept in place on a rewrite. The file is named after the title at
creation (lowercase ASCII slug, `-2`, `-3`… on collision) and never renamed:
the id is the identity. Ids are `n` and 8 base32 characters drawn at random,
checked against the folder. A Markdown file without front matter (or with
an unreadable one) is a note too: its title is its first `# ` heading or its
file name, its id is derived from its file name, and it gets a front matter
on its next write. Nothing else is stored: every call rereads the folder
under the store's mutex, and a write goes through a temporary file of the
same folder, synced, then renamed. The clock and the source of the ids are
injectable (`notesfs.Deps`).

## Attachments

A file the user attaches to a message is a `ports.AttachmentPart`: its id,
the original file name, the media type, the size and a kind (`image`,
`text`, `pdf`, `office`, `audio`, `video`). The bytes are never in the
message: they are in a `ports.AttachmentStore`, content-addressed by the hex
SHA-256 of the bytes ([ADR 0030](../adr/0030-attachments.md)). The SQLite
codec stores the part as metadata only (`"type": "attachment"`); a message
saved earlier with an inline `ImagePart` still loads.

`internal/domain/attachment` holds the rules, without I/O of its own:
`Detect` finds the media type from the first bytes (magic numbers; for a zip,
the `mimetype` entry of ODF or the main part of `[Content_Types].xml` of
OOXML; an ISO media brand; text in UTF-8, UTF-16 with its byte order mark,
or Windows-1252), never from the name; `Add`
checks the files added to a message (per-file size, kind, then the count and
total size with the parts the message already holds) before storing any of
them, and returns their parts; `CheckMessage` checks a message's
attachments as a whole. Only the first zip entries are looked at, and only
the first entry of a name is inflated, bounded; an ODF `mimetype` must be
the first entry, stored, and one of the three known types. The limits are
`ports.Settings.Attachments` (`attachments` in `config.yaml`; defaults
32 MB per file, 10 files and 64 MB per message). Going over one is
`attachment.too_large`, `attachment.too_many` or
`attachment.message_too_large`, with the size and the limit in bytes; a
recognised format Kleia does not take is `attachment.unsupported_type`, and
binary content (no known format, not text once decoded) `attachment.binary`
(`name`), when it is attached. A Compound File (OLE2) is told by the names
of its streams: a legacy .doc, .xls or .ppt is `attachment.legacy_office`
(`name`, `format`), an encrypted OOXML document `attachment.encrypted`; a
macro-enabled package (.docm, .xlsm, .pptm) is detected by its main part's
content type, an ODF package holding macros by `Basic/` or `Scripts/`
entry names (media type suffixed `.macroEnabled`), both refused as
`attachment.unsupported_type` (E17-11). A `.doc`, `.xls` or `.ppt` name
gives the format of a legacy refusal; the stream names do otherwise. The
sizes and the count of the files are checked before any is opened.

`attachment.Keeper` is the only path that stores or deletes blobs, under
one lock. `Register` checks and stores the files of one registration
(`Add`) and holds them in memory, one registration per file under its
name; `Claim(refs)` returns the held parts of a message, in the order of
its `ports.AttachmentRef`s (`{ID, Name}`), each under its name, checked
with `CheckMessage`; `Release`
ends it once the message is saved (the registrations are spent) or refused
(they stay, for another try). `DeleteConversation` deletes the conversation
through `ConversationStore.Delete`, which returns, in the same transaction,
the attachment ids no remaining message references, and deletes those
blobs but the held ones: a blob registered for, or being saved in, another
message is never removed. `Discard`, at quit, deletes the blobs registered
and never sent that no message references
(`ConversationStore.AttachmentIDs`). `Sweep`, at startup, deletes the
stored blobs (`AttachmentStore.List`, with their stored time) that no
message references, once older than `attachment.SweepGrace` (1 h): a crash
between the store and the save leaves nothing behind. `Held(ids)` gives the
parts still registered among ids (the composer's, to check a new file
against them); `Unregister(id, name)` ends the first registration of
that file when the user removes it before sending, and deletes its blob
once no one holds it and no saved message references it; a registration
in a message being sent is marked removed and stays held until its
`Release(ctx, refs, saved)`, which deletes the blob then if the message was
not saved (a failure leaves it to the sweep). The same bytes attached as
two files are one blob with two registrations: a ref claims one
registration of its id under its name (an id, or a name, registered by no
one, or already claimed, is `attachment.not_found`), so two messages sent
at once with the same bytes keep their own names, and `Release(saved)`
spends the claimed name.

### Sending attachments

`ChatService` (Wails) registers attachments before the message is sent.
`PickFiles(batch, accepted)` opens the native file dialog from Go (multiple
selection, behind the `wails.FilePicker` interface: `Desktop.FilePicker()`
in the application, a double in the tests), so the WebView never supplies
the paths of the picker; once the dialog closes it emits
`attachments:picking` (`wails.Picking{batch, names}`) for the composer to
show the files loading, then registers them one by one. A drop from the
file manager goes through Go as well (E17-5): the main window enables Wails'
native file drop (`EnableFileDrop`), and `Desktop.FileDrops()`
(`wails.FileDrops`, a double in the tests) delivers each
`WindowFilesDropped` event as a `wails.FileDrop` with its paths and the drop
target under the pointer, the value of the `data-file-drop-target`
attribute. Only the chat screen marks a target, the whole window while it is
shown (`chat`, `wails.DropTargetChat`); a drop elsewhere, the settings for
one, is ignored. `ChatService` keeps the paths of a drop on the chat under a
handle (the last 8 unclaimed ones, paths only, nothing registered before the
claim) and emits `attachments:dropped` (`wails.Dropped{drop, names}`); the
composer shows the names loading and claims the drop once with
`AttachDropped(drop, accepted)`, which registers the files as `PickFiles`
does. Go never hands the paths back to the composer, but in Wails v3.1.0 the
dropped paths do cross the page: the platform gives them to the runtime,
which reports them with the target's attributes (`handlePlatformFileDrop`,
then the `FilesDropped` window call). Page code can therefore forge a drop,
paths and target included; `data-file-drop-target` is a filter for the user
experience, not a security boundary. A forged drop gets exactly what a
registration by path always allowed: the same protected-zone refusal and the
same limits. The registration by path itself is not bound to the interface
(no `AttachPaths` method). Each file is
registered on its own, in order, and gets an `AttachResult{name,
attachment?, error?}`: a refused file carries its `ErrorPayload` and the
others are kept. `accepted` are the ids the composer already holds
(`Keeper.Held`): the count and the total size include them and the files
kept before, so `attachment.too_many` and `attachment.message_too_large`
refuse the files past a limit at attach time, in pick order.
The user chose the paths, so the allowed folders of the files module do not
apply, but Kleia's protected zones do (`fsguard.OutsideProtected`,
`files.protected_zone`). The count and the sizes are checked from `Stat`
before the file is read; it is then opened once, checked on its handle (a
regular file within the per-file limit) and read through a reader bounded by
that limit. A folder is `attachment.is_directory`; a file
that cannot be read, or is not a regular file (a FIFO is never opened),
`attachment.unreadable`; all with `name`. And
`AttachBytes(name, mediaType, data, accepted)` for a paste (E17-6): the
bytes the page read from the paste event, checked against the `accepted` ids
like the files of `PickFiles`, returned as one `AttachResult` (the declared
type only names unnamed bytes, `pasted.png`; the content decides). The
composer names what it pastes ("Pasted image 14:05.png", "Pasted text.txt",
from the locales) and attaches a pasted text longer than
`AttachmentLimits().pasteTextChars` (setting `attachments.paste_text_chars`,
5,000 by default) as a file. Its chips show loading as soon as the paste
happens; the files are then read one by one, and one over
`AttachmentLimits().maxFileBytes` is refused (`attachment.too_large`) without
being read. The limits are read again when the field gets the focus and at
each paste (no event tells a settings change). A clipboard holding only
unnamed images beside plain text and HTML (a spreadsheet or document copy)
pastes as text. Text the composer types in goes through
`execCommand('insertText')`, so Undo takes it back. It never reads the
clipboard outside a paste event, and Kleia has no clipboard access on the Go side. WebKit's pasteboard
reader hands the files copied in Finder to the paste event as `File`
objects, with their names and bytes (to be confirmed by hand in the packaged
app); the page reads them and sends the bytes, so no path crosses the page
for a paste, and a `text/uri-list` of `file://` URLs is never followed. An
image of the clipboard WebKit names `image.png` (no file of the disk) is
renamed after the time of the paste.
`RemoveAttachment(id, name)` frees the file removed from the composer
(`Keeper.Unregister`); the composer frees its attachments when the user
opens another conversation or leaves the chat, and keeps them when a send is
refused. In the frontend, the composer (`features/chat`,
`model/attachments.ts`) warns on a chip, and blocks sending, when the
selected model does not read it natively (`NATIVE_ONLY`,
against `ModelEntry.capabilities.reads` from `ModelService.Selection`), or
cannot read a PDF without selectable text (`AttachmentInfo.noText`, for a
model that does not read PDFs). An
error's parameters are formatted through a table keyed by its code
(`PARAM_FORMATS` in `shared/errors/appError.ts`): the sizes of
`attachment.too_large`, `attachment.message_too_large` and
`attachment.images_too_large` in binary units
("32 MB", as the settings write them), a `kind` through
`attachmentKinds.<kind>`, never raw.
`Send(id, text, attachments)` takes `wails.AttachmentRef{id, name}`s
(TS `{id, name}[]`) in the order the user attached them; the text may be empty (or only spaces: the message then has no text
part) when there is one attachment at least.
`session.Manager.Start(ctx, id, text, refs...)` claims them from
`session.Deps.Attachments` (the Keeper) before taking its own lock, and
gives them back if the conversation is busy; titles a conversation whose first
message has no text after its first attachment, and releases them after
the save. The user message stays `OriginUser`: an attachment never taints
the conversation.

The agent (`agent.WithBlobs`, the attachment store) checks a new message's
parts against the model on their metadata first
(`attachment.unsupported_by_model`), then resolves them before adding it,
and resolves the whole history before each model call, in a copy of the
messages: an image `AttachmentPart` becomes its label then an `ImagePart`
prepared for the model (see "Images sent to the model" below), a text its
content between delimiters (see "Text files" below), a PDF a document or
its extracted text (see "PDF documents" below), an office document its
extracted text (see "Office documents" below), an audio or a video its
transcript (see "Audio and video" below); any other kind fails with
`attachment.kind_not_supported` (`kind`, `name`); a missing blob of the new
message fails with `attachment.not_found` (`id`). An earlier attachment whose
blob is gone becomes, in the request only, the placeholder
`[attachment: <name> — no longer available]` (`agent.Missing`), and the
agent emits one `agent.Notice` per Send with the code
`attachment.missing_omitted` (`names`). A provider adapter never receives an
`AttachmentPart`, and an attachment is never dropped silently.

### Images sent to the model

Kleia decodes PNG, JPEG, GIF and WebP (`golang.org/x/image/webp`, pure Go).
`Add` reads the header of an image (`imageprep.Check`, `image.DecodeConfig`)
when it is attached: one it cannot decode is `attachment.image_unreadable`
(`name`), one of more than `imageprep.MaxPixels` (40 MP) pixels
`attachment.image_too_large` (`name`, `width`, `height`), before any byte is
decoded, so a decompression bomb never is. A HEIC or HEIF photo
(`image/heic` for `Detect`) is converted to JPEG by `Keeper.Register`, before
its lock, through the `ports.ImageConverter` port
(`attachment.WithImageConverter`): the blob is the JPEG, named after the
photo with `.jpg` (`attachment.JPEGName`), so the WebView shows its
thumbnail and every model reads it. The adapter `internal/adapters/imageconv`
runs `/usr/bin/sips -s format jpeg` on macOS, on a private temporary copy,
without a shell, with a timeout (30 s, `WaitDelay` 2 s), the last 4 KB of
its error output kept in the error, and a bounded read of the result; a
conversion that fails or times out is `attachment.conversion_failed`
(`name`). Elsewhere `imageconv.Unavailable` fails with
`ports.ErrConversionUnavailable` and the photo is
`attachment.unsupported_type`. AVIF stays refused.

Before each request, the agent prepares each image with
`internal/domain/attachment/imageprep` (pure computation): `Prepare` decodes
it (a GIF's first frame), downscales it with Catmull-Rom so its long side is
at most `Capabilities.MaxImageSide` (Anthropic 1568, OpenAI-compatible
servers 2048, `imageprep.DefaultMaxSide` 2048 when unknown), its aspect
ratio kept, applies its EXIF orientation (read from a JPEG's APP1 segment
only, by a bounded parser of our own, `imageprep.Orientation`; the EXIF of
a PNG or a WebP is not read), and always
re-encodes it: JPEG (quality 85) for a JPEG or an opaque WebP, PNG for a
PNG, a GIF or a WebP with transparency. The encoders write no metadata, so
no EXIF (location, device) reaches the model; the stored blob is never
changed. Over `Capabilities.MaxImageBytes` (5 MB for Anthropic;
`imageprep.DefaultMaxBytes`, 20 MB, when unknown), counted base64-encoded as
it is sent, an opaque PNG becomes JPEG, then the JPEG quality goes down to
55, then the sides shrink by a quarter, ten encodings at most (the image is
scaled and oriented once per size, only re-encoded as the quality goes
down); what still does not fit is `attachment.image_too_large`, a corrupt
body `attachment.image_unreadable`. At most `imageprep.MaxDecodes` (2)
images are prepared at once, process-wide. The model reads `[image: <name>]`
(`agent.Label`) before each image, so it can refer to it, in the order the
user attached them. A request has two image budgets: `Capabilities.MaxImages`
(Anthropic 100) and `Capabilities.MaxRequestImageBytes`, the prepared
images counted base64-encoded (Anthropic 24 MB, under its 32 MB per
request; 0: none). A new message whose images alone break one is refused
before it is added: `attachment.too_many_images` (`count`, `limit`,
`model`) or `attachment.images_too_large` (`size`, `limit`, `model`).
Otherwise the agent keeps, from the newest, the images within both budgets
and replaces the older ones, label included, by
`[image: <name> — not shown, over the model's image limit]`
(`agent.OverLimit`), in the request copy only, and emits once per Send the
notice `attachment.images_trimmed` (`model`, `count`, `names`): a
conversation is never stuck, and a text-only message always goes through.
The prepared images are kept across requests in an `agent.ImageCache`
(least recently used out, 64 MB, keyed by blob id and limits,
`agent.WithImageCache`; one per `session.Manager`), holding the prepared
bytes only; a cached image is sent only while its blob is still stored
(`Blobs.Has`). Within one Send, an image is prepared once at most, whatever
the cache keeps. Anthropic receives an image block (base64 source with
its media type), an OpenAI-compatible server an `image_url` part with a
`data:<type>;base64,` URL.

### Text files

A text, code or data file (plain text, Markdown, source code, CSV/TSV,
JSON, YAML, XML, HTML as source, logs) is detected from its content as
`text/plain` with its charset (`utf-8`, `utf-16le`, `utf-16be`,
`windows-1252`), never `text/html`: nothing renders it, and the asset route
serves it as text under its sandboxing CSP. `attachment.DecodeText` decodes
it (byte order mark removed; Windows-1252 through
`golang.org/x/text/encoding/charmap`) and refuses binary content: a NUL
character, or one control character, C1 control or undecodable character
in twenty; the CSI escape sequences of a coloured log (`ESC [ … m`) are not
counted, and kept. `Add` records its line count (`AttachmentPart.Lines`, codec
`lines`, `AttachmentInfo.lines`).

Every model reads a text: the agent resolves it to one text part,
`<file name="<name>">…</file>` (`attachment.FileText`), the name escaped
in its attribute and any `</file` of the content neutralised (`<\/file`),
so a file cannot close its own delimiter. It is user content, never
external content.

The text budget of one attachment is `attachment.TextBudget(limits,
contextWindow)`: the setting `attachments.max_text_kb`
(`AttachmentLimits.MaxTextBytes`, 200 KB by default), capped to half the
model's context window at four characters a token. `ChatService` reports a
file over the setting when it is registered (`AttachmentInfo.overflow`:
`size`, `limit`, `lines`, `keptLines`). At send, `attachment.Settle` applies
the budget to each new text, first in `session.Manager.Start` (with the
capabilities known, so the refusal is synchronous and the composer keeps its
chips), then in the agent with the model it calls: over the budget with no
choice is `attachment.over_budget` (`name`, `size`, `limit`, `lines`,
`keptLines`). The choice comes with the ref, `wails.AttachmentRef.overflow`
(`"truncate"` or `"summary"`; anything else is `command.invalid_arguments`),
as `ports.AttachmentRef.Overflow`; `Keeper.Claim` turns it into
`AttachmentPart.Derived` (`ports.AttachmentDerived{Mode, ID, Chunks,
Lines}`, codec `derived`):

- `truncated`: the model reads `attachment.Head` of the text, cut at a line
  boundary within the budget, then the marker
  `[… truncated: showing <kept> of <total> lines]`
  (`attachment.TruncatedText`, inside `<file … truncated="true">`); the
  message records the lines sent (`Derived.Lines`). An earlier text over the
  budget with no choice is sent the same way.
- `summary`: the summary the Keeper holds for these bytes, else
  `attachment.summary_missing` (`name`). The model reads it inside
  `<file … summarized="true">`, after the line
  `[Summary of <name>, made from <n> chunks; the full text is not shown]`
  (`attachment.SummaryText`).

A summary is made by `session.Manager.Summarize(ctx, conv, ref, progress)`:
the summary model is the first local model of `Models.Available()`
(`ModelInfo.Local`, from the provider's `local` flag or a loopback base URL,
`cost.IsLocal`), otherwise the conversation's (`Selection`).
`summary.SummarizeDocument` cuts the text into chunks at line boundaries
(`summary.ChunkBytesFor`: 32 KB, or a third of a small window, less the
room of the header: `summary.DocumentChunks`), summarizes each (map) then
combines the summaries in batches that fit one call, level after level,
until one is left (reduce, the plan in `summary.Steps(chunks, size)`), so
every call's text fits the chunk size; through the LLM port, as the user's
content, telling progress after each call. The usage of each call,
partial usage of a failed one included, is recorded through
`session.Usage`, cancelled or not; a failure to record it is
`session.ErrUsageNotRecorded`, logged by the Wails boundary, and the
summary is done all the same. `Keeper.Summarize` reuses a summary a saved
message sent of the same bytes (`ConversationStore.SavedSummary`, a query
on `$.derived` by id) while its blob is stored, otherwise reads and decodes
the bytes, runs it outside its lock, stores the summary as a blob
(`AttachmentStore.Put`) and holds it with the registration; a summary
already held is returned at once, and one made meanwhile by another call
wins (the new blob is deleted unless held or referenced). `PlanSummary`
estimates it (`summary.EstimateDocument`, chars/4, priced by
`Usage.Price`). Summaries run one at a time per attachment id;
`CancelSummary(ref)` cancels it, and so does the Keeper when no one holds
the attachment any more (`Keeper.OnForget`, registered by `session.New`).
`selected` (in `PlanSummary`, `Summarize` and the Wails calls) makes the
conversation's model summarize: the retry the user is offered after the
local model failed. A derived blob is referenced by the
messages that send it (`ConversationStore.AttachmentIDs` and `Delete` read
`$.derived.id` too) and held with its registration (`Keeper` `Unregister`,
`Release`, `Discard` and `Sweep` delete it with the bytes, unless
referenced). In Wails: `ChatService.EstimateSummary(conversationID, id,
name, selected)` → `SummaryEstimate{provider, model, local, chunks, steps,
inputTokens, outputTokens, cost, priced, currency}`, `Summarize(
conversationID, id, name, selected)`, which returns at once and emits
`attachments:summary` (`wails.SummaryProgress{id, name, state: running |
done | failed | cancelled, done, total, derived?, error?}`), and
`CancelSummary(id, name)`.

In the frontend, `features/chat/model/attachments.ts` keeps the choice as
the chip's `attachment.derived` (`toRef` sends it as `overflow`) and the
summary's step as `chip.summary` (`estimating`, `confirm`, `running`,
`failed`); `blocked` waits for a choice (`undecided`). `withRefusal` gives
a chip the overflow of a send refused with `attachment.over_budget`.
`components/OverflowChoice.tsx` shows the three choices, the estimate to
confirm (model and provider; cost, free, or unknown), the progress with
Cancel, the retry with the conversation's model after the local one failed,
and the choice made (`DerivedNotice`, also on the card of the sent message).
Accessible names start with the visible label
(`Send truncated: <name>`); the focus moves to the control of each new step
(`data-focus-target`), and the steps are announced by the chips'
always-mounted live region (`OverflowAnnouncement`). The composer cancels
a summary still running when the user opens another conversation or leaves
the chat.

`ChatMessage.attachments` carries the metadata of a user turn's attachments,
so `Open` shows them in a reopened conversation (`Turn.attachments` in the
frontend). Their bytes reach the WebView only through Kleia's asset handler
(`wails.AttachmentHandler`, mounted by `wails.AssetMiddleware` in the Wails
asset server, in-process, no network listener):
`GET /attachments/<id>[?name=<file name>]` serves a stored blob with the
media type detected from its bytes, `Content-Disposition: inline;
filename*=UTF-8''<name>`, `X-Content-Type-Options: nosniff`, and, for
anything but an image, `Content-Security-Policy: default-src 'none';
sandbox`. Anything but a well-formed id of a stored blob is a 404; an id is
never a path.

### PDF documents

A PDF reaches a model that reads PDFs (`Capabilities.PDF`) as itself: the
agent resolves it to `[pdf: <name>]` (`agent.DocumentLabel`) then a
`ports.DocumentPart{Name, MediaType, Data}`, the stored bytes as they are,
in the request copy only. Anthropic sends a `document` block (base64 source,
the name as `title`), an OpenAI-compatible server a `file` part
(`{"filename", "file_data": "data:application/pdf;base64,…"}`), the form
OpenRouter takes. A request's native PDFs fit `Capabilities.MaxPDFPages`
and `MaxPDFBytes` together (Anthropic 100 pages, 20 MB before encoding; 0:
no limit), counted from the newest part (`agent.pdfPlan`, once in `settle`
for the new message, once per request for the whole history): an older one
over them is read as text, and the agent emits once per Send the notice
`attachment.pdf_as_text` (`model`, `names`). A PDF read natively is sent
whole: `settle` drops a choice made over the text budget.

Any other model reads its text: `attachment.ReadDocument(ctx, extractor,
limits, part, data)` (the text of a text file; for a PDF, `ports.TextExtractor`,
then `attachment.PagedText`: `[page 2 of 12]` before each page,
`[page 3 of 12 — no selectable text]` for an empty one), then the pipeline
of text files above (`FileText`, `Settle`, `Head`, summaries: `Keeper.Text`
returns the extracted text). A PDF no page of which has text is
`attachment.no_text_layer` (`name`), refused at send for such a model (in
`session.Manager.Start` already); an extractor failure is
`attachment.document_unreadable` (`name`). In the history, a PDF that gives
no text becomes `[pdf: <name> — not shown, no text could be extracted and
the current model can't read PDFs]` (`agent.Unextracted`), and the agent
emits once the notice `attachment.documents_omitted` (`model`, `names`).
The extracted text is never stored.

`Keeper.Register` opens a PDF before its lock
(`attachment.WithTextExtractor`): it stores its page count
(`AttachmentPart.Pages`), refuses it when protected by a user password
(`ports.ErrDocumentEncrypted` → `attachment.encrypted`, `name`) or over
`AttachmentLimits.MaxPDFPages` (`attachments.max_pdf_pages`, 500 by default;
`attachment.too_many_pages`: `name`, `pages`, `limit`), and keeps one the
extractor cannot read (`ports.ErrDocumentUnreadable`), its page count
unknown. `ChatService` (`wails.WithTextExtractor`) reports, when a PDF is
registered, its text over the text budget (`AttachmentInfo.overflow`) and a
PDF without text (`AttachmentInfo.noText`). In the frontend, `readNatively`
removes the overflow and the choice of a PDF's chip while the selected model
reads PDFs (a refused send can bring them back, `withRefusal`), and
`chipWarning` warns "This PDF contains no selectable text"
(`chat.attachments.noText`) for one that does not; the chip and the card
show the page count.

The extractor every reader of documents is given (the Keeper, the
sessions, `ChatService`) is the gate of document analysis,
`internal/adapters/docrouter` (E38-4, E47-10): a `ports.TextExtractor` over
one module, the Kleia toolkit below. Kleia embeds no reader since E38-18, and
[ADR 0086](../adr/0086-refocus.md) removed the other readers the desktop
reached itself and the per-type routing table. The gate finds the type from
the media type (`docrouter.TypeOf`: `ports.DocumentType` `pdf`, `image` for
any `image/*`, `office` for the Office and OpenDocument types the
attachments take, `ebook` for `application/epub+zip` (ADR 0067, not an
attachment type), `other`) and hands the document to the module when the
settings name it as the reader of documents and it supports the type; the
text carries the module's id (`ExtractedText.Module`). A module that finds
no text (`ports.ErrDocumentNoText`) gives a textless result with the pages
it counted, so a scan keeps its page count; any other failure (encrypted,
unreadable, too large, a cancellation) is the gate's answer. A type nothing
reads is `document_analysis.not_configured` (`type`): no reader chosen, a
type the module does not support, a module not configured
(`ports.ErrModuleNotConfigured`), or a remote module without the user's
consent. Attachments pass it through, keep such a PDF at registration for a
model that reads PDFs natively (and refuse it when sending to one that does
not), refuse an Office document at once, and show an earlier one in the
history as its placeholder.
`cmd/assistant` builds the gate with `docrouter.FromSettings(settings,
module)` from `ports.Settings.Documents`, at start and again on every
change of the settings. `ports.DocumentAnalysisSettings` holds `Provider`
(`documents.provider`: `kleia_toolkit`, or empty, the default, for no
reader) and `ConsentedAt` (`documents.consented`, per module id). A remote
module (`docrouter.Module.Remote`) the user never consented to is never
called: the module does not check the choice nor the consent itself,
`FromSettings` is the gate. `documents.routes`, the table earlier versions
wrote, is a retired key (`yamlconfig`'s `retirements`): a table that sent a
type to `kleia_toolkit` is carried over to `provider: kleia_toolkit` before
the key is dropped.
`wails.DocumentsService` is the Documents section of the settings: `View`
gives the reader, whether the toolkit's address leaves this computer, whether
it is consented to, and the types the toolkit reads; `SetProvider` saves
`kleia_toolkit` or no one (`settings.unknown_provider` for anything else),
never records a consent, and writes one `provider choice changed` log line,
provider ids only, on a change. `Consent` records the dated consent to a
toolkit off this computer; the interface calls it only when the user confirms
the "Documents leave this computer" dialog, on choosing the toolkit or from
the "Give consent" of a toolkit chosen without one. A module is a
`docrouter.Module`, a struct of function fields (`ID`, `Supports`,
`Extract`).
Whether a document sent to an endpoint leaves the machine (ADR 0057's
consent) is `ports.LeavesMachine(url, trusted)`: false for a loopback host
(`localhost`, `127.0.0.0/8`, `::1`) or a trusted endpoint.

The module `kleia_toolkit` (E38-5, [ADR 0065](../adr/0065-self-hosted-toolkit.md),
E45-3) is `toolkitgrpc.Client.DocumentModule(ports.ToolkitSettings)`: PDFs,
images, Office documents and EPUB books read by the toolkit's gateway over
gRPC, through an upload and a job (see
[Kleia toolkit gateway](#kleia-toolkit-gateway)). It is `Remote` exactly when
`ToolkitSettings.LeavesMachine()` (off loopback and not trusted). Its
endpoint is fixed at build: `cmd/assistant` builds the module again from
`Settings.Toolkit` on every change of the settings, with the gate, and
swaps the gate and the module together, so the address a document is sent
to is always the one its remote flag and the consent were judged on. A
remote toolkit uses the consent of `documents.consented`; an unreachable
one is `settings.provider_unreachable {id: kleia_toolkit}`, a busy one
`settings.provider_busy`, and nothing else reads the document. Before anything is
uploaded, an EPUB's zip directory is read on the desktop
([ADR 0067](../adr/0067-epub-through-the-toolkit.md), `pandoc.Protected`: a
`META-INF/rights.xml`, or a `META-INF/encryption.xml` encrypting anything
but fonts, is `ports.ErrDocumentEncrypted`), and a document over 100 MiB
is `document_analysis.too_large`. On the gateway, an EPUB goes to
`internal/adapters/pandoc` (`pandoc.New(Options{ID, URL, HTTP, MaxBytes,
Timeout})`, a `ports.TextExtractor` that runs `Protected` again, then posts
`{"text": <base64>, "from": "epub", "to": "json"}` with `Accept:
application/json` to pandoc-server's root). The answer's `output` is the
pandoc JSON AST, split at each level-1 header (also inside a `Div`) into
`ExtractedText.Chapters` (`{Title, Text}`; the text before the first header
is an untitled chapter); a `{"error"}` answer is
`ports.ErrDocumentUnreadable`, a book with no text
`ports.ErrDocumentNoText`, and the statuses map as docling's. Any other
document goes to `internal/adapters/docling`, which only the gateway uses:
`docling.Extractor(url, Options{ID, HTTP, MaxBytes, Timeout})` posts a PDF,
an image or an Office document (named `document.<ext>` from its media type)
as multipart `files` to `<url>/v1/convert/file` of the gateway's
docling-serve, with no key, `to_formats=md`, `do_ocr=true` and
`image_export_mode=placeholder` (no base64 image in the Markdown), and
returns `document.md_content` (untrusted document content). A document over
`MaxBytes` (100 MiB) is `document_analysis.too_large {limit, unit: mib}`
before anything is sent, as is a 413. 401/403 are
`settings.provider_unauthorized`, 404/405 `settings.provider_unsupported`
(an older docling-serve), 400/422 and a `status` other than `success`
`ports.ErrDocumentUnreadable`, an empty Markdown `ports.ErrDocumentNoText`,
anything else (a dial failure, the `Timeout` of 300 s, a 5xx, an answer that
is not JSON) `settings.provider_unreachable`, all with the id
`kleia_toolkit`; no retry, redirects refused, one warning per failed call
without the document or its text, none on a cancel. docling-serve does not
read `ebook`.

### Office documents

DOCX, XLSX, PPTX, ODT, ODS and ODP (kind `office`) reach every model as
their text: no provider reads them natively. `attachment.ReadDocument`
returns the module's Markdown (`ExtractedText.Text`) and, for a spreadsheet
(`attachment.IsSpreadsheet`), cuts each sheet to
`AttachmentLimits.MaxSheetRows` (`attachments.max_sheet_rows`, 1000 by
default) with `attachment.CapSheets`: on the Markdown, each `## <sheet>`
heading then one table, the header row and the first rows kept, then the
marker `[sheet "Sales" truncated: 1000 of 5000 rows]`
(`attachment.SheetMarker`); it returns the sheets cut
(`attachment.Document{Text, Sheets []ports.SheetCut}`). The text then goes
through the pipeline of text files (`<file>` delimiters, `Settle`, the
choice over the budget, summaries). The agent's `settle` records the sheets
cut with the new message (`AttachmentPart.Sheets`, codec `sheets`), and
`AttachmentInfo.sheets` (`{sheet, shown, total}`) carries them to the
interface when the file is registered (`registeredInfo`) and in the thread;
the chip and the card show one line per sheet (`SheetNotes`,
`chat.attachments.sheetTruncated`), a notice that does not block the send.
`Keeper.Register` opens an office document before its lock, like a PDF: a
password is `attachment.encrypted`, any other failure
`attachment.office_unreadable` (`name`), refused at once. In the history,
one that gives no text becomes `[office: <name> — not shown, no text could
be extracted]` (`agent.UnextractedOffice`), and the agent emits once the
notice `attachment.office_omitted` (`names`). The fidelity of the
Markdown (headings, tables, one section per slide) is the module's: Kleia
embeds no reader since E38-18.

### Audio and video

An audio or a video (kinds `audio`, `video`) reaches every model as its
transcript, made by the `ports.Transcriber` of the provider chosen for
transcription (`remotetranscriber`, ADR 0057), never as its sound (ADR
0038). The composer starts
it as soon as the file is registered: `ChatService.Transcribe(conversationID,
id, name)` returns at once and emits `attachments:transcription`
(`wails.TranscriptionProgress{id, name, state: running | done | failed |
cancelled, percent, durationSeconds, error?}`); `CancelTranscription(id,
name)` stops it. `session.Manager.Transcribe(ctx, ref, language, progress)`
mirrors `Summarize`: one run per blob (the same bytes running are
`agent.busy`), cancelled by `CancelTranscription` or by the Keeper's
`OnForget`; it hands the transcriber the bytes
(`TranscribeRequest{Data, Language, MaxDuration}`, the limit
`AttachmentLimits.MaxAudioDuration`, `attachments.max_audio_minutes`, 60 by
default) and codes its failures: `transcription.unavailable`,
`attachment.audio_unreadable` (`name`), `attachment.too_long` (`name`,
`limit` in minutes), `transcription.language_unsupported` (`language`);
the transcriber's own codes pass through (`transcription.not_configured`
with no provider chosen, `settings.*`, …).
`Keeper.Transcribe` returns a transcript already held, or one a saved message
keeps (`ConversationStore.SavedTranscript`, a query on `$.transcript` by id)
while its blob is stored; otherwise it reads the bytes, runs the transcriber
outside its lock, stores the transcript as a blob (JSON: its segments in
milliseconds, `attachment.EncodeTranscript`) and holds it with the
registration (`AttachmentPart.Transcript{ID, Decoder}`, with `Duration` and
`TextBytes`). The blob is referenced like a summary (`AttachmentIDs`,
`Delete` read `$.transcript.id`; `Unregister`, `Release`, `Discard`, `Sweep`
delete it with the bytes, unless referenced). `Claim` and `Peek` refuse an
audio or a video without one: `attachment.transcript_missing` (`name`).

`attachment.ReadPart` is the text a model reads of any part read as text:
for an audio or a video, the transcript rendered one `[hh:mm:ss] text` line
per segment (`attachment.RenderTranscript`, `[no speech detected]` without
any); for a document, `ReadDocument`. The agent's resolver, `Keeper.Text`
and `session.settleText` all go through it, so a transcript follows the
pipeline of text files: `<file name="…" transcript="true">` delimiters
(`attachment.TranscriptText`, `TruncatedTranscriptText`), `Settle`, the
choice over the budget, summaries. `ChatService.AttachmentTranscript(
conversation, id)` → `TranscriptView{durationSeconds, segments: [{start,
end, text}]}` (seconds) is what the "Show transcript" dialog of the card
reads.

In the frontend, `features/chat/model/useAttachments.ts` keeps the chip's
`transcription` step (`running`, `done`, `cancelled`, `failed`); Retry is
offered after `transcription.unavailable` and
`transcription.not_configured` (whose message points to Settings ›
Transcription), and `blocked` waits for every audio and video to be transcribed (`untranscribed`). The
chips of the same bytes share one run: its events move every chip of that id,
a request answered `agent.busy` waits for the run going on, and removing a
chip cancels the run only when no other chip holds the bytes. A language
unsupported without `language` (one the model detected) reads the message of
the `§unknown` context (`UNKNOWN_CONTEXT` in `shared/errors/appError.ts`).

### Dictation

The composer dictates a message (E17-14, [ADR 0039](../adr/0039-dictation.md)).
The webview records the microphone: `features/chat/api/recorder.ts`
`startRecording()` (`getUserMedia` + `MediaRecorder`, WebM/Opus then MP4, the
fixed `AUDIO_BITS_PER_SECOND` of `model/dictation.ts`) → `{ stop():
Promise<{data, mimeType}>, cancel() }`, every track stopped on stop, cancel
or unmount, or once the recorder ends by itself (a microphone unplugged:
`stop()` then settles at once, with what was recorded, else
`NotReadableError`); it rejects with a `DOMException` read by its name. The main
window's capabilities are explicit (`wails.MainWindowPermissions`, set on
`WebviewWindowOptions.Permissions`): the microphone allowed; the camera, the
location, notifications and clipboard read denied. macOS asks from
`NSMicrophoneUsageDescription` (both plists, `fr.lproj/InfoPlist.strings`).

`wails.DictationService` (`NewDictationService(ports.Transcriber, settings)`,
on the session's transcriber) has `Ready()`, called before the microphone
is opened (`transcription.not_configured` with no provider chosen,
`transcription.unavailable` with no transcriber), and `Transcribe(ctx,
data)` → plain text (`ports.Transcript.Text()`), synchronous: the frontend cancels
its promise to cancel the transcription. It stores nothing, emits nothing,
logs no byte. It applies `attachment.EffectiveLimits`: an empty recording is
`dictation.unreadable`, one over `MaxFileBytes` `dictation.too_long`
(`limit`, the minutes of `MaxAudioDuration`) without transcribing; the
transcriber gets `TranscribeRequest{Data, Language (settings), MaxDuration}`
and its failures are coded by the service: `ErrAudioTooLong` →
`dictation.too_long`, `ErrAudioUnreadable` → `dictation.unreadable`, the
others as for an attachment (`transcription.unavailable`,
`transcription.language_unsupported` with or without `language`), the
transcriber's own codes unchanged, a cancelled call `cancelled`.
`ChatService.AttachmentLimits()` gives the composer `maxAudioSeconds`.

`internal/adapters/remotetranscriber` (E38-2) is the
`ports.Transcriber`, on a provider of the settings of kind `openai`
(`New(Options{Provider, Model, MaxUploadBytes, Secrets, HTTP, Locator,
Runner, Sender, Toolkit})`; another kind, or no address, is
`settings.provider_unsupported` {`id`, `capability`}). The `Transcriber`
prepares what is sent (below) and hands `[]Piece{Data, Format, Offset,
Duration}` to a `Sender` (E45-4): the built-in HTTP sender, unless
`Options.Sender` names another (its failures then logged once by the
Transcriber). The HTTP sender reads the key after the decode and posts a
multipart form to `<BaseURL>/audio/transcriptions`, no retry. A recording whose sniffed format
the endpoint takes (flac, m4a, mp3, mp4, mpeg, mpga, ogg, wav, webm) and no
larger than `MaxUploadBytes` (25 MiB by default) is sent as it is, unless a
system ffmpeg is there and the container can carry a picture (mp4, m4v, mov,
webm, mkv: the picture of a video never leaves the machine, E38-3); any other
needs a system ffmpeg (`ports.BinaryLocator`, run by `ports.ProcessRunner`
with a fixed argv, no shell, capped by `-t` at `MaxDuration` + 1 s), which
decodes the sound alone to 16 kHz mono WAV, cut in Go into chunks of
min(10 min, (`MaxUploadBytes` − 64 KiB) / 32 000 B/s) sent one after
another, their times moved by the chunk's offset. Without it, such a
recording is `transcription.format_unsupported` {`format`} or
`transcription.file_too_large` {`limit`, MiB} before anything is sent. It
asks for `verbose_json` (the language name normalised to its ISO 639-1
code); a 400 on `response_format` on the first request switches the call to
`json`, one segment per upload timed by it. Provider failures keep a port
sentinel under a code: 401/403 `settings.provider_unauthorized`, 404/405
`settings.provider_unsupported` (a `model_not_found` is unavailable), 413
`transcription.file_too_large` with `source` `provider` (the message of the
`§provider` context, `CONTEXT_PARAMS` in `shared/errors/appError.ts`), a
missing key
`settings.provider_key_missing`, no answer `settings.provider_unreachable`;
each failed call logs one `transcription: remote provider failed` line
(provider, status, error; never the sound, the text or the key), as does a
recording dropped after its upload because the provider measured it over
`MaxDuration`; a cancel none. An empty decode is unreadable. The session and the dictation pass a `settings.*`,
`transcription.not_configured`, `transcription.file_too_large` or
`transcription.format_unsupported` code through unchanged
(`errcode.PassesThroughTranscription`). A transcript it made names its
provider (`Transcript.Provider`, in memory only).

The transcription choice (E38-3, ADR 0057) is
`ports.TranscriptionSettings.CapabilityChoice`, with `ConsentedAt`,
`ConsentedTo` (the base URL the consent was given for) and `MaxUploadMiB`
(YAML `transcription.{provider, model, consented_at, consented_to,
max_upload_mib}`; the provider is checked when the transcriber is built,
not when the file is read). `remotetranscriber.Check(settings)` validates
the choice without building it: `settings.unknown_provider`,
`settings.provider_unsupported`, or `settings.consent_required` {`id`} when
`TranscriptionSettings.ConsentMissing(baseURL, trusted)` (the sound leaves
the machine with no consent for that address); `TranscriptionView.unavailable`
is its code. `remotetranscriber.Select(settings, opts)` builds it: an
empty choice is `transcription.not_configured` (E38-16), an unknown id `settings.unknown_provider` {`id`}, another kind
`settings.provider_unsupported`. The id `kleia_toolkit` (E38-13, ADR 0065)
is no provider (E45-7, ADR 0084 § Deployment): `Check` applies
`ConsentMissing` to the toolkit's `BaseURL()` and `Trusted` (a consent
stored for `<url>/v1` before no longer matches and is asked again), and
`Select` names no model for it (the gateway's alone, ADR 0084), a
provider naming the toolkit only (`ID`, so `New` asks no OpenAI endpoint of
a transcriber with a `Sender`), and sends
through `Options.Toolkit(settings.Toolkit, model)`, the gateway's
`toolkitgrpc.Client.TranscriptionSender` that `cmd/assistant` passes
(none: `settings.provider_unsupported`; ADR 0084, E45-4). Its transcriber
never splits (`Transcriber.whole`): a recording it takes goes as it is
whatever the upload limit, and the sound a system ffmpeg decodes goes as
one 16 kHz mono FLAC (`-c:a flac -f flac`, its length read from
STREAMINFO), through an upload of purpose `AUDIO` and a transcription job. `remotetranscriber.Following` is the one
transcriber the session (attachments) and `DictationService` share in
`cmd/assistant`: `Refresh(config.Current)` rebuilds it on every saved
change, reading the settings under a mutex that covers the whole rebuild
(`Apply(settings)` for fixed settings), and a transcription in flight finishes on the one it started on; a
choice that does not build fails every transcription with its code until
another is applied. `wails.TranscriptionService` is the "Transcription"
section: `View` (the choice, the language, the OpenAI-compatible providers
with `remote`, whether a system ffmpeg is found, the upload limit),
`SetProvider` (consent stamped from `TranscriptionDeps.Now` when the sound
leaves the machine, kept for the same choice; one `provider choice changed`
line when the provider changes, `none` naming no choice) and
`SetLanguage`. The YAML key `transcription.model_size` of the removed
local runtime is read and ignored, never written back. Whether content leaves
the machine is `ports.LeavesMachine(baseURL, trusted)` for every capability:
loopback or `ProviderConfig.Trusted` stays, anything else leaves;
`ProviderConfig.Local` only means no cost. `SetProvider` takes
`kleia_toolkit` with an empty model (the toolkit's), and `View` offers the
toolkit apart from the providers (`TranscriptionView.toolkit`, with
`remote`).

`wails.ToolkitService` (E38-21, ADR 0065) is the "Kleia toolkit" section:
`View` (the saved `url`, `defaultURL`, `trusted`, `remote` and the
`capabilities` whose choice names the toolkit, `ports.ToolkitUsers`, and
`hasKey`, `ToolkitSettings.KeyFits()` computed on read; it sends nothing),
`Health` (bounded to 3 seconds: the `grpc.health.v1` check of the saved
endpoint's gateway, `ToolkitDeps.Health`, then `ToolkitDeps.CheckKey`,
`toolkitgrpc.Client.Health` and `CheckKey` in the composition root; one
`state`, `unreachable`, `unauthorized` when the key is refused, or `ready`;
the interface calls it after rendering the section, which never waits for
it) and `Set({url, trusted, consent, apiKey, clearKey})`
(`settings.invalid_url` for an address that is not http or https;
`settings.invalid` for a key and `clearKey` at once). A typed key goes to
`ToolkitDeps.Secrets` under the reference of the saved `BaseURL()`'s host
(`ports.ToolkitKeyRef`: `provider/kleia_toolkit/<16 hex of the SHA-256 of
the host>`), before the one configuration write that names it
(`toolkit.api_key`, `toolkit.api_key_for`); the previous reference, when
another, is deleted after the write (a failure logged), and a failed write
deletes the new one. `clearKey` deletes the key after the write. `Set`
writes and deletes only references under `provider/kleia_toolkit/`, the
only ones `yamlconfig` accepts in `toolkit.api_key`, and
`ToolkitSettings.KeyFits` holds only for the reference of the address's own
host. A key that would remain over http off loopback is
`settings.insecure_transport`, before any keychain write; a keychain that
fails to write, or is missing, is `settings.keychain_unavailable`, with
nothing saved (E45-2, ADR 0084). A new endpoint (`ports.SameEndpoint`, or a change
of trust) withdraws the consents given for the previous
one, and a new address deletes the key unless one is typed in the same
save; a new key alone keeps the consents. The consents withdrawn are the
transcription's and the embedder's when they name the toolkit, and
`documents.consented_at[kleia_toolkit]`. When the new endpoint leaves the
machine and a capability uses the toolkit, `Set` needs `consent`
(`settings.consent_required` {`id: kleia_toolkit`} without it) and records
it, dated by `ToolkitDeps.Now`, for each of them (the transcription's bound
to the toolkit's `BaseURL()`). It logs one `toolkit endpoint changed` line (`kind`,
`leaves_machine`, `capabilities`; no address) and, for a key saved or
cleared, one `toolkit key changed` line (`kind`, `saved`), and calls the composition
root's `apply`, which moves the transcriber, the gate of document analysis
and the embedder at once.

`wails.SetupService` (E38-15, ADR 0057) decides whether the setup wizard
of the first launch opens: `Status` lists what the setup lacks (`llm` when
`catalog.EffectiveDefault` finds no model, as the model selector does, then
`ports.UnconfiguredCapabilities`: transcription with no choice, no reader
of documents, no embedder) and is `needed` when
something lacks and `Settings.Setup.CompletedAt` (YAML
`setup.completed_at`, RFC 3339) is zero. `Complete` dates it and logs one
`setup wizard completed` line with what still lacks. It saves nothing else:
the wizard (`features/settings/components/SetupWizard.tsx`, shown by the
app shell in the central area) saves each choice through the sections'
services (`SettingsService` for the providers, `TranscriptionService.SetProvider`,
`DocumentsService.Consent` and `SetProvider`, `KnowledgeService.TestEmbedder`
then `SetEmbedder`), so validation, consent records and log lines are the
settings'. The vector store is not one of its steps.

`features/chat/model/useDictation.ts` is the state machine: `idle` →
`starting` (`DictationService.Ready()`, then the microphone) →
`recording` (elapsed time) → `transcribing` → `idle`; a refused `Ready`
(`transcription.not_configured`) records nothing and shows its message.
The recording stops by itself
`AUTO_STOP_MARGIN_SECONDS` (2 s) before
`recordingLimitSeconds(maxAudioSeconds, maxFileBytes)` (the size at the
fixed bit rate), counted from when the recorder started, so that the
decoder never finds it over the limit; it is transcribed, with a notice
naming the limit of the settings. Esc while it starts, records or
transcribes is caught on `document` in the capture phase,
`preventDefault` and `stopPropagation`, unless a dialog or a popup
(`listbox`, `menu`: the "/" skill menu) is open, which Esc closes first:
ChatView's Esc, which stops the agent, skips a handled key. A new scope (conversation) or the composer
unmounted cancels it. The text goes in through the composer's `insert` (the
paste's, one undo step), after a space when the character before the cursor
is not one (`spaced`); an empty transcript is a notice, nothing typed in.

### Estimating a message

One estimator counts the tokens of attachments, everywhere Kleia counts
them (E17-15): `attachment.Estimator{Caps, Limits}`, in the domain, from
the metadata of a part only. `Add` records the size of an image as
displayed (`AttachmentPart.Width`, `Height`, its EXIF orientation applied)
and the length of a decoded text (`TextBytes`); the Keeper records the
length of the text a model reads of a PDF or an Office document (as
`ReadDocument` gives it: page markers included, sheets cut) when it
inspects it, so an office chip counts its text, not the size of its zip; `Settle` again when a document is sent, and a summary its length
(`AttachmentDerived.Bytes`); the SQLite codec keeps them with the part. An
image counts by the rule of the provider, `Capabilities.ImageTokens`, on
its size once prepared (`imageprep.PreparedSize`, the model's
`MaxImageSide`, then to `Capabilities.MaxImagePixels`, the pixel count a
provider downscales to before counting, about 1.15 MP for Anthropic):
`ports.ImageTokensArea` (width × height / 750, Anthropic, and any provider
that sets no rule) or `ports.ImageTokensTiles` (85 + 170
per 512-pixel tile, fitted in 2048 and the short side brought down to 768:
the OpenAI-compatible adapter when its server reports nothing). A PDF the
model reads natively, within its `MaxPDFPages` and `MaxPDFBytes`, counts
`attachment.PDFPageTokens` (1,500) a page plus its text; over them it is
sent, and counted, as text; any document read as text, its text (or its summary) within the
text budget, at `attachment.CharsPerToken`. A size or a length unknown, in
a message saved earlier, falls back on the size of the file.
`summary.Estimate(msgs, est)` counts the messages with it, for the
conversation summary and for the composer, and `summary.Overhead` the
system prompt and the tools sent (none to a model without tools): the
summary's threshold (`Summarizer.Maybe(ctx, conv, system, tools...)`, the
attachment limits in `summary.Config.Limits`) counts what the composer
counts. Summing the images and the native PDFs of one request in a single
request budget is not done yet.

`session.Manager.EstimateMessage(conv, text, refs)` estimates a message to
come with the model of the conversation: the registered attachments are
read with the user's choices (`Keeper.Peek`, as `Claim` does, without
claiming them), the conversation as the model reads it (`summary.Context`,
after its summary), its input cost from the price grid (`Usage.Price`, the
message alone: the output is unknown before sending), and the window of the
model. `ChatService.EstimateMessage(id, text, refs)` returns
`wails.MessageEstimate{tokens, attachments[{id, name, tokens}],
contextTokens, window, exceedsWindow, cost, priced, local, currency}`;
`exceedsWindow` is set when the context and the message are over a known
window, and never blocks the send; the composer hides the warning while an
answer streams, in a polite live region that stays mounted. The composer asks again, 300 ms after
the message, its refs or the selected model (its identity,
`useModelSelection`) last changed (`useEstimate`, which keeps only the
answer to its last request and forgets the estimate of a message emptied), shows each
attachment's tokens on its chip and the total, with the cost of a priced
remote model, in the metadata style of the usage line (E7-14), which keeps
the provider's counts.

### Attachments in the thread

`Open` tells, per attachment, whether its bytes are still stored
(`AttachmentInfo.available`, one `AttachmentStore.Has` per distinct id; a
check that fails leaves it available, its action reports the failure). A
part may carry `Pages` and `Duration` (stored as `pages` / `durationMs`;
`AttachmentInfo.pages` / `durationSeconds`), shown when known; E17-10 fills
`Pages` (see "PDF documents"). In the frontend, `UserTurn` shows the attachments above the text
(`TurnAttachments`): the images as a grid of lazy thumbnails from the asset
route that open `AttachmentLightbox` (the shared `Dialog`; previous / next,
Left / Right), the other files as cards. The chat's Esc-to-stop ignores a
key pressed while a dialog is open, so Esc only closes the lightbox. A
missing blob, or a thumbnail whose image fails to load, reads "File no
longer available".

A card's actions are the user's own, not tool calls: they go neither
through the security core nor to the journal, as attaching does not.
`ChatService.OpenAttachment(conversationID, id)` and
`SaveAttachment(conversationID, id)` look the id up in that conversation
(`ConversationStore.Load`, the latest message holding it), else among the
attachments registered for the message being written (`Keeper.Held`, the
composer); an id of another conversation, or whose blob is gone, is
`attachment.not_found` (`id`).

The name of a copy is `wails.SafeFileName(name, mediaType)`: last element
only, no control or format character (bidi override, zero-width, BOM), no
reserved character, no leading dot, not a Windows device name (also before
the first dot), at most 120 bytes. Its extension is kept only when it is one
of the detected media type's (an allowlist: documents and source code that
open in an editor for text, `.png`, `.pdf`, the OOXML and ODF ones…);
otherwise the type's own is appended, so a text file named `run.command`
is copied as `run.command.txt` and opening it never runs a script. Save as
proposes the same name.

`OpenAttachment` writes the copy, mode 0600, to `wails.AttachmentCopies`
(one folder per session, `os.MkdirTemp` under the system's temporary
folder, a subfolder per id) and opens it with the default application
(`wails.FileOpener`, Wails' `Browser.OpenFile` through
`Desktop.FileOpener()`); a failure is `attachment.open_failed` (`name`). A
copy goes with its blob: the Keeper tells each blob it deletes
(`attachment.WithOnDelete`, a callback wired in `cmd/assistant` to
`AttachmentCopies.Forget`), whichever path deletes it (a removed chip, a
deleted conversation, the startup sweep). The copies folder is removed at
quit (`OnShutdown`), and `AttachmentCopies.Sweep` removes at startup the
`kleia-attachments-*` folders a crashed session left.

`SaveAttachment` opens the native save dialog from Go (`wails.SaveDialog`,
`Desktop.SaveDialog()`) with the safe name proposed, then writes the bytes
atomically where the user chose, with the mode of the file it replaces or
0644; a cancelled dialog does nothing. The user chose the place, so the
allowed folders of the files module do not apply, but Kleia's protected
zones do (`attachment.save_protected`, `name`); a failed write is
`attachment.save_failed` (`name`).

### What the model reads natively

`ports.Capabilities` says which attachment kinds a model reads natively
(`Images`, `PDF`; `Reads(kind)`, `NativeKinds()`) and, when known, its image
limits (`MaxImageBytes`, `MaxImages`; zero: unknown). Anthropic models are
declared (images and PDF, 5 MB per image, 100 images per request). For an
OpenAI-compatible provider, `catalog.Discover` asks the server, in turn, as
LM Studio (`/api/v0/models/{model}`: `type: vlm` reads images), Ollama
(`POST /api/show`: capability `vision`) and OpenRouter (`/models`:
`input_modalities` `image` and `file`); a model listed without any of these
fields (the OpenAI API) is "not reported" and keeps the defaults (tools, no
native attachment). A success, a "not reported" or a model the server does
not know is kept while the provider points at the same server; a server out
of reach keeps the defaults for `catalog.DiscoveryRetry` (30 s) before it is
asked again. Concurrent discoveries of a model share one request, and the
other models of a server are asked only through the API it answered with. The provider setting `native_attachments` (`[image, pdf]`, or `[]`),
when present, replaces the attachment kinds the server reports. The catalog
serves each model with the capabilities it knows at the time of the call;
`session.ModelInfo` and the Wails `ModelEntry` carry them to the interface
(`capabilities: {reads, maxImageBytes, maxImages}`). The model list, the
selection and each run discover first.

Only images need native support today (`agent.nativeOnly`, a table by kind):
every other kind becomes text any model reads (E17-9 to E17-11; E17-10
decides when a PDF goes native). Before a new message is added, the agent
checks its parts (an `ImagePart` or an image `AttachmentPart`) against the
model: one it cannot read refuses the message with
`attachment.unsupported_by_model` (`kind`, `model`), before the
attachments are resolved, and nothing is sent. In the history, an image
the model cannot read is replaced, in the request only, by a model-facing
placeholder naming the file (`[image: holiday.jpg — not shown, the current
model can't read images]`); the conversation keeps the image. When a
conversation that holds such images switches model (`session.SetModel`), the
user is told once, at the switch, by an `agent.Notice` with the code
`attachment.images_omitted` (`model`, `count`, `names`), sent to the
interface as an `agent:event` of kind `notice`.

`internal/adapters/attachmentfs` keeps one file per blob in
`appdirs.Dirs.Attachments` (`attachments/` under `Data`, listed in
`Protected()`: the files module never reads nor writes it), fanned out by the
first two characters of the id. A blob goes through a temporary file of its
folder, synced, then renamed; storing bytes already there writes nothing but
refreshes its stored time (the file's modification time, which `List`
returns for the sweep). An id that is not 64 hex characters
(`attachment.IsID`) is unknown, never a path. `cmd/assistant` wires the
store under `appdirs.Dirs.Attachments`, the Keeper (sweep at startup,
`Discard` in the Wails `OnShutdown` hook) and the asset handler.

## Conversation export

"Export", in the menu of a conversation of the list (`ConversationRow`,
after Rename), saves the whole conversation as one Markdown file (F1-9).

- The interface renders the Markdown (`features/chat/model/export.ts`,
  `conversationMarkdown`) from the conversation as `ChatService.Open` gives
  it (`fromState`): `# <title>` (the untitled name when empty), then per
  turn a `## User` or `## Assistant` heading (`chat.export.*`, in the
  language of the interface), then, in the order they happened, the texts
  verbatim (they are Markdown already), one `- ` line per tool call the
  answer's `parts` name (the thread's `activityLine`, F1-8: a sub-agent's
  calls are not written), one `- ` line per attachment of a user turn
  (`chat.export.attachment`, by its name), and a `> ` line for an answer that
  failed (its error message, "Stopped." when cancelled). Consecutive lines
  form one list; the blocks are one blank line apart and the file ends with a
  line break. Every line Kleia writes (the title, the actions, the
  attachments, the failure) is backslash-escaped over the ASCII punctuation
  CommonMark escapes, its line breaks made spaces: what the model or a file
  named reads as plain text, never a heading, a link, an autolink or markup.
- `ChatService.Export(id, name, markdown)` (`internal/adapters/wails`) loads
  the conversation first (unknown: `conversation.not_found`, no dialog),
  then opens the native save dialog (`wails.SaveDialog`,
  `SaveFile(ctx, directory, name)`) in the first folder the files tools may
  write in (`Settings.Folders()[0]`; "" when none, the system's default),
  proposing `SafeFileName(name + ".md", "text/plain")`. A cancelled dialog
  writes and records nothing.
- The file is written by the registered `files.create` Command
  (`wails.ExportWriter`, `WithExportWriter`, looked up in `cmd/assistant`)
  with `{path, content, overwrite: true}` (the native dialog already asked
  about replacing) and `Invocation{Conversation: id, Chain: [{user,
  "user"}], UserApproved: true}`: the path chosen in the dialog is the
  approval of that one write, with no second prompt at "confirm"
  ([ADR 0092](../adr/0092-calls-the-user-approved-beforehand.md)). Every
  other step of the security core applies: a "forbidden" rule refuses it,
  the files guard keeps it inside the allowed folders and out of Kleia's own
  folders, the journal records the user's call, `approved` where the rules
  would confirm it, automatic otherwise (`files.create` is automatic by
  default; none in incognito with the Audit log switch). An incognito or contaminated conversation can be
  exported.
- The result gives the error: the call's own code when it has one (the
  files tools' refusals carry `files.no_folder`, `files.outside_folders`,
  `files.protected_zone` with the `path`), else `forbidden` / `rejected` →
  `conversation.export_refused` and any other failure →
  `conversation.export_failed`, both naming the file (`name`, its base
  name). The interface shows it as a toast (`App`); a written file or a
  cancelled dialog shows nothing.

## MCP client

`internal/adapters/mcpclient` connects the MCP servers of the settings
(`mcp.servers`) with the official Go SDK
([ADR 0013](../adr/0013-mcp-client.md)): a local program over stdio or a remote server over Streamable HTTP. The
composition root starts its `Manager` after the registry and stops it on
shutdown.

- Each server is a supervised connection: handshake, `tools/list`, then it
  waits for the end of the connection or `tools/list_changed`. A failure to
  start (`mcp.start_failed`), to answer (`mcp.handshake_failed`) or a lost
  connection (`mcp.crashed`) removes its tools and retries after 1 s,
  doubled up to 60 s (`mcpclient.Backoff`, clock injectable). The other
  servers are not touched.
- Each tool is a `command.Handler` named `<server>.<tool>` (tool name
  lowercased, other characters than `a-z0-9_` replaced by `_`), whose schema
  is the server's `inputSchema`. A tool the core cannot wrap is skipped
  with `mcp.invalid_schema`, a duplicate name with `mcp.name_collision`;
  a server whose id is a module's prefix is refused and never touches it.
  The ids of Kleia's own tools and modules, on or off, are reserved
  (`ports.ReservedServerIDs`, [ADR 0099](../adr/0099-programs-back.md)):
  the settings refuse one with `mcp.reserved_id`. A server saved with one
  before is kept in the file as written, secrets included: the loader
  decides on the decoded servers (`ports.ReservedServers`, so a merge key or
  an alias spells the id as well), `mcpclient` never starts it and gives it
  `mcp.reserved_id` as its status, and `cmd/assistant` tells the user at
  launch (`config.reserved_servers`) until it is renamed. A test of
  `cmd/assistant` derives
  every prefix of the built-in default rules, modules and program profiles
  and checks each is reserved.
  A list change replaces the server's tools (`UnregisterPrefix` then
  `Register`); a call in flight keeps its Command.
- Every MCP tool is `SideEffect` + `Untrusted`, with no default rule: it
  asks the user until a rule says otherwise, and its result taints the
  conversation. The built-in default rules never apply to it, whatever its
  name: the core resolves it as `policy.Call.Foreign` (its source is `mcp`),
  and the policy skips the patterns that came from the defaults alone. The handler's context carries the Command's time limit and
  the user's stop; the SDK cancels the request on the server.
- Output: the text contents joined, other contents summarised (`[image]`),
  the structured content as `Output.Data`; `isError` fails with the
  server's text.
- A local program gets its own variables and a short list of Kleia's
  (`PATH`, `HOME`, locale…), never the rest of the environment.
- Secret variables and headers are `secret: true` in the YAML, their values
  in the keychain under `mcp/<server>/<env|header>/<name in lowercase>`.

`MCPService` (`internal/adapters/wails`: `List()`, `Add(draft)`,
`SetEnabled(id, enabled)`, `Remove(id)`) is the "MCP servers" section of
the settings: each change is saved and applied at once (`Manager.Apply`
restarts the changed servers only), and every status change emits
`mcp:changed`. Its refusals are codes (`mcp.invalid_server` with the
`field`, `mcp.duplicate_server`, `mcp.unknown_server`,
`mcp.missing_secret`, `settings.keychain_unavailable`).

## Semantic search

Epic E16 lets the assistant search the user's files by meaning
([ADR 0014](../adr/0014-local-semantic-search.md)).

`ports.Embedder` turns a batch of texts into vectors: `Embed(ctx, purpose,
texts)` returns one vector per text, in order, and `Model()` names the model
and the size of its vectors. The purpose (`EmbedDocument` or `EmbedQuery`)
lets an embedder add the model's query or document prompt. Failures are
the port's sentinels (`ErrEmbeddingUnavailable`, `ErrEmbeddingUnauthorized`,
`ErrEmbeddingRateLimited`, `ErrEmbeddingMismatch`), tested with
`errors.Is`. Vectors of two models are never compared: a change of model
means a full reindex.

`internal/ports/embeddertest` is the deterministic fake of the tests: a
normalised bag of hashed words (lowercased, accents removed), so texts that
share words are close and a search over fake vectors behaves like a crude
semantic search.

`ports.KnowledgeIndex` keeps the chunks of the indexed sources and their
vectors. A source is a `KnowledgeRef` (kind `file` and an absolute path,
kind `email` and the email tools' message reference
`<account>[.<stamp>]:<id>`; notes and memories later) with the fingerprint
of its content. `Upsert` replaces every chunk of a source in one
transaction, `Forget` removes them, `Sources` lists them with their chunk
counts, and `Search` returns the best chunks of a query (text and/or
vector), inside its `KnowledgeFilter` when it has one (ADR 0064). Each chunk
carries `KnowledgeMeta`: account, `Folders` (multi-valued: a Gmail message
has several labels, ADR 0068), sender, `SenderDomain` and date. A
`KnowledgeMatch` on folders keeps a chunk when one of its folders is among
the values; negated, when none is. `KnowledgeFilter.Matches` is the
reference semantics both stores implement, and the `@E23-2` contract
scenarios run on both.

`internal/adapters/sqlite` implements it in its own database,
`appdirs.Dirs.Knowledge` (`knowledge.db` in the data folder), opened by
`OpenKnowledge` with its own versioned migrations:

- `knowledge_sources` and `knowledge_chunks` (text, position, model and
  dimensions of the vector, and the metadata: `account`, `folders` — a JSON
  array, filtered through `json_each` —, `sender`, `sender_domain`, `at` in
  Unix seconds); `knowledge_fts`, an FTS5 index with the tokenizer of the
  conversation search (`unicode61 remove_diacritics 2`). The `email
  metadata` migration, after the `chunk page` and `chunk chapter` ones,
  moved the single `folder` of earlier chunks into `folders`,
  lowercased `sender` and filled `sender_domain` from it, keeping every
  chunk;
- `chunks_vec`, a sqlite-vec `vec0` table of `int8` vectors (quantised from
  unit float32 vectors, `vec_quantize_int8(…, 'unit')`). Its size depends on
  the model, so `SetModel` creates it: a new model empties the index and
  returns `rebuild = true`. Vectors of another size are refused with
  `ports.ErrKnowledgeModelMismatch`;
- a search takes up to four times the limit (at least 20) from the vector
  search and from BM25, then merges them with Reciprocal Rank Fusion
  (k = 60). The keyword query is built from the words of the input, each one
  quoted and joined with `OR`: the FTS5 syntax of the input is never
  interpreted.

The knowledge index and `appdirs.Dirs.Models` (the downloaded models) are
protected zones.

`internal/adapters/qdrant` is a second implementation, on a Qdrant server
(ADR 0058). The Kleia toolkit's gateway keeps its indexes on it
([below](#kleia-toolkit-gateway)); the desktop no longer opens it itself
(ADR 0086), and reaches it only through the toolkit's index. `New(Options{URL, APIKey,
Secrets, Collection, DialOptions, Now})` talks to Qdrant's gRPC API (ADR 0083)
through the generated stubs of the official Go client, over a connection of
its own: the URL's port is the gRPC port (6334 when absent), `https` means
TLS, and the key is read from `ports.Secrets` at each call and sent as the
`api-key` metadata. Each call has a 30 s deadline; `Close` releases the
connection when the gateway stops. `SetModel` checks once that
the server is Qdrant 1.10 or later and never deletes a collection that is
not Kleia's (no meta point, not empty, not Kleia's vectors). One collection (`kleia` by default) holds a meta point
(the model and its dimensions), a source point per source (no vector) and a
chunk point per chunk (its payload: kind, ref, position, text, `account`,
`folder` — an array, a single string on a point written before ADR 0068,
both matched alike —, `sender`, `sender_domain`, `date`), with a dense
vector `dense` (cosine) and a sparse
vector `bm25`: the chunk's words, folded unicode61-like (every nonspacing
mark stripped), counted under their FNV-1a 32-bit hash and weighted by the
collection's `idf` modifier. Point ids are UUIDs derived from (type, kind,
ref, position). A search is one Query API request fusing a dense and a
sparse prefetch by RRF, with the SQLite index's limits; a change of model
recreates the collection. A failure is `knowledge.store_unreachable`
(`ports.ErrKnowledgeStoreUnreachable`), `knowledge.store_rejected` (a 400,
or a server older than 1.10), `knowledge.store_unauthorized`
(`ports.ErrKnowledgeStoreUnauthorized`), `knowledge.store_foreign_collection
{collection}` or `settings.provider_key_missing {id: qdrant}`, logged once per failed request without content or key;
nothing is written locally instead. The `@E16-2` scenarios run against the
SQLite index, the Qdrant index (`TestKnowledgeIndexContractOnQdrant`, on a
fake Qdrant server) and the toolkit's index
(`TestKnowledgeIndexContractThroughTheToolkit`). A
`knowledge.store_rejected` during an upsert or a search drops the cached
model, so a collection recreated by another machine is read again.
`Check(ctx)` is the connection test the gateway's `Index.Check` runs: it
reads the version, the key and the collection's ownership, never creates
nor deletes, and logs one warning per failure (kind and code, never the
key).

The store is the capability `vector_store` (ADR 0057, 0086),
`ports.KnowledgeSettings.Store` (`ports.KnowledgeStore`): no provider is
the local index, the provider `kleia_toolkit` (E45-5) the Kleia toolkit's
index, through its gateway ([below](#kleia-toolkit-gateway)). The toolkit's
index has no URL, collection or key of its own, only `ConsentedAt`; it uses
the toolkit's address, trust and key. `cmd/assistant` gives the indexer and
`knowledge.search` a swappable index (`storeIndex`): when a save changes
the store's inputs (its kind, the toolkit's `BaseURL()` and whether the
consent is missing; the toolkit's key and trust are read at each call and
do not count), it cancels the running pass, then opens the new store's
index before the pass the save starts, which fills it; the previous store
is left untouched and the SQLite index stays open.
`toolkitgrpc.Client.StoreIndex(settings)` opens the toolkit's index,
refused with `knowledge.store_consent_required` while the toolkit leaves
the machine with no consent recorded
(`KnowledgeStore.ToolkitConsentMissing`). A failure of the store, a key
that cannot be read included (`ports.ErrKnowledgeStoreKey`), keeps its code
in the indexer's progress and in `knowledge.search`'s error
(`knowledge.StoreFailure`): nothing falls back to the local index.
`KnowledgeService.Get` lists a remote store's sources within 3 s and shows
a failure with the store. `wails.KnowledgeService` has `SetStore` and
`TestStore` (`KnowledgeDeps.CheckStore`). `ports.ToolkitUsers` lists
`vector_store` after `embedding`, so a new toolkit address withdraws the
store's consent with the others (`ToolkitService.Set` records it again
with the user's). A `knowledge.store` section an earlier version wrote for
a Qdrant server of the user's is a set of retired keys
(`yamlconfig/retired.go`): it loads as the local index.
`CheckStore` runs the gateway's `Index.Check`. Each installation keeps its
id, a random UUID, in `<data>/installation-id` (`appdirs.Dirs.Installation`,
protected; `toolkitgrpc.InstallationID`, rewritten when invalid; never in
the settings): without it, the toolkit's index fails with
`knowledge.store_unreachable`.

### No embedded embedder

Since E38-17 Kleia embeds no embedding runtime and downloads no embedding
model (ADR 0057, ADR 0065): the embedder is the provider the user chose, a
provider of the settings or the Kleia toolkit, whose `llama-server` serves
the Granite model Kleia used to embed. The build embeds no runtime on any of
the six targets, and nothing downloads a model.

An index built by the embedded embedder of an earlier Kleia records its
model (`granite-embedding-311m-multilingual-r2-q8_0`): the first pass with
the embedder the user then chooses, whose model is `<provider>/<model>`,
calls `SetModel` with another model, which empties the index and embeds
everything again. Until an embedder is chosen, the pass and
`knowledge.search` answer `embedding.not_configured` and the old vectors are
never compared with anything.

### Embedders

`internal/adapters/embedder` implements `ports.Embedder` over one
`Client` of the OpenAI-compatible `/v1/embeddings` endpoint: batches of 32
texts, vectors put back in the order of their `index` and scaled to unit
length (the index quantises unit vectors), a count or a size other than the
model's failing with `ErrEmbeddingMismatch`, 401/403 →
`ErrEmbeddingUnauthorized`, 429 → `ErrEmbeddingRateLimited`, anything else →
`ErrEmbeddingUnavailable`.

- `Provider` calls an `openai` provider of the settings (OpenAI,
  OpenRouter, LM Studio, Ollama), its key read from `ports.Secrets` at each
  request. Its model is named `<provider>/<model>`: the same model name on
  two providers is two models for the index.
- `Select(settings, secrets, client)` takes the `ports.KnowledgeEmbedder`
  of the settings (a `ports.CapabilityChoice`, the vectors' `Dimensions`
  and the `ConsentedAt` of a remote provider) and returns the provider it
  names (`settings.unknown_provider` when it is gone); an empty choice is
  no embedder, `embedding.not_configured` (E38-17), never a hidden
  default.
  `ports.ResolveProvider(settings, id)` resolves the name of a provider of
  the settings, for the embedder, the transcriber and their settings
  sections alike; `kleia_toolkit` is never one (E45-7: the toolkit is
  reached through its gateway, every call site handling it apart with the
  toolkit's address, trust and key); `Check(settings)` (run by
  `Select`, so on every pass and search) refuses a toolkit off loopback,
  not trusted, with no `ConsentedAt` (`knowledge.embedder_consent_required`
  {`id`}, E38-21), whatever the file says;
  `ModelOf` sends `ports.ToolkitEmbeddingModel` for the toolkit chosen with
  no model. The toolkit's embedder is built by the `ToolkitFactory` given
  to `Select` (`Select(settings, secrets, client, toolkit)`), the gateway
  client's `Embedder` in the composition root (ADR 0084, see
  [Kleia toolkit gateway](#kleia-toolkit-gateway)); with none it is
  `settings.provider_unsupported`. Its model is `kleia_toolkit/<model>`,
  its failures are the embedder's codes, logged once, and never fall back
  to another embedder. The composition root counts the toolkit's URL among
  the embedder's inputs: moving it starts a pass on the new address.
- `Probe(ctx, ProbeOptions{Provider, Model, Secrets, Client})` sends one
  text to a provider's model and returns the size of its vector, with no
  size expected, bounded to 30 seconds when neither its context nor its
  client sets a deadline; an answer without a vector is
  `knowledge.embedder_no_vector`. A failure of `Probe` or of
  `Provider.Embed` writes one `provider call failed` warning to the
  application log (`capability`, `provider`, `code`), never the texts or the
  key.
- `Code(err)` maps a failure to its code: the code of a coded failure
  (`embedding.not_configured`, `settings.unknown_provider`,
  `knowledge.embedder_consent_required`), otherwise
  `knowledge.embedder_unauthorized`, `knowledge.embedder_rate_limited` or
  `knowledge.embedder_unavailable`; the Wails classification uses it.

Real responses of `llama-server` (the server of the toolkit's embeddings)
and Ollama (the same protocol as the providers, no billed request) are recorded in `testdata/recorded` and
replayed. The probe's answers of OpenAI, Mistral and an OpenAI-compatible
server are hand-written from the documented API shapes in
`testdata/handwritten` (its README), until real recordings replace them.

### Indexer

The user's choices are `ports.Settings.Knowledge` (`knowledge` in the YAML
file): `Sources` (absolute files and folders), `Embedder` (a provider, a
model and its dimensions, plus the date of the consent to a remote provider,
`consented_at` in RFC 3339; zero is none chosen) and `Store`. The
`idle_seconds` of an earlier Kleia (the idle delay of the removed embedded
engine) is read and ignored, never written back.

`internal/modules/knowledge` runs the `Indexer`. A pass:

1. gets the embedder of the settings (`Deps.Embedder`; none chosen fails
   the pass with `embedding.not_configured`, a provider no longer in the
   settings fails it instead of switching models) and calls
   `SetModel`: a new model empties the index, so everything is embedded
   again;
2. lists Kleia's own content (`Deps.Content`: notes, conversations,
   memory, below) and forgets the items no longer listed, then the
   `.md`, `.markdown`, `.txt` and `.text` files of the sources
   through a guard whose allowed roots are the sources and whose protected
   zones are the application's (`fsguard`): Kleia's folders inside a source
   are skipped, so are hidden folders, and a link cannot lead outside;
3. forgets first every indexed file no longer listed (deleted, or in a
   source the user removed), and a file that became too large or binary;
4. embeds, in batches of 16 chunks, the items of Kleia's own content, then
   each file, whose fingerprint differs from the one in the index (a file's
   is the SHA-256 of its content), and stores each at once (`Upsert`): a
   pass stopped by a restart resumes with the items left; Kleia's own
   content is counted with the files (`Progress.Files`, `Done`);
5. then indexes each feed of another module (`Deps.Feeds`: the mail) the
   same way, counted by account.

Every kind of source other than files comes through one seam, a
`ports.KnowledgeFeed` (ADR 0068 § The seam): Kleia's own content
(`Deps.Content`) as well as the mail (`Deps.Feeds`). A feed has its `Kind`,
`List(sources, indexed)` — the items its sources keep (`KnowledgeItem`:
reference, metadata, an optional fingerprint, an optional `Version`,
`Later` for an item still changing), the references to hold and the accounts that failed — and
`Read(refs, each)`, which reads the items given and calls `each` with the
sections of each one (`KnowledgeSection`: a text, chunked on its own, and
the metadata of its chunks, the item's when it has none), in order, so that
the indexer embeds and stores it before the next is read; a feed may keep
one connection per account for the whole read. The indexer passes it the
sources of its kind in every scope (`Deps.Scopes`; none means no scope
includes the kind, and the feed lists nothing) and what the index holds of
the kind; it forgets what is neither listed nor held, then reads, embeds
and stores each item whose fingerprint differs from the index's and that
is not `Later`. An item without a fingerprint of its own (a mail) gets the
SHA-256 of its reference, a frozen projection of its metadata (account,
sorted folders, sender, sender domain, date, page, chapter) and its
`Version`, the provider's version of a content that can change behind its
reference (an edited Outlook draft): a field added to `KnowledgeMeta` reads
no indexed item again. The indexer stays the only embedder and the only writer of
the index. A failing account is a `Progress.Failures` entry (`kind`, `account`,
`code`): its indexed items are held, its other reads are left to the next
pass, and the pass ends `idle`. An item that cannot be read (gone since the
listing) is skipped, the others of its account still read. Only the
embedder or the store fails a pass. `Progress.Accounts` counts each feed's
items by account (`total`, `done`).

The email module's feed (`email.NewFeed(Deps)`, `internal/modules/email/feed.go`)
groups the email sources by account. Only an account the settings no longer
declare is skipped, its mail forgotten; a declared account that cannot be
used now (disabled, the module disabled, a configuration that does not
decode) has its mail held. Whether an account can be indexed is decided by
its kind, before anything is opened (no keychain, no mail app reached):
IMAP, Gmail and Outlook (`email.IndexingSupported`); the mail apps are
`email.indexing_unsupported {account}`. The mailbox must also offer
the optional `email.IDLister` capability (`ListIDs(IDQuery{Mailboxes,
Since})`: every message of the folders, all of them when none is named,
since a day, with its folders, sender and date); the IMAP adapter does it in
one session: a `LIST`, then per folder a `UID SEARCH SENTSINCE` (the day
before the since, the exact instant being checked after) and a `FETCH
ENVELOPE`. A folder absent from the `LIST`, or refused as `[NONEXISTENT]`,
holds nothing; any other refusal fails the account, so nothing is forgotten
on a transient one. The Gmail adapter maps label names to ids
(`labels.list`), runs `messages.list` per label (`labelIds`, `after:` the
second before the since day, 500 per page; no label: all the mail but spam
and trash, `includeSpamTrash` only for a SPAM or TRASH label), then reads
the labels, `From` and the date of each message once in `format=metadata`,
50 per batch request (`/batch/gmail/v1`); a message's folders are the names
of all its labels but the state ones (`UNREAD`, `STARRED`, `IMPORTANT`),
which would re-index a mail on each read. The Outlook adapter walks
`mailFolders` and their `childFolders` into paths (`Projects/Kleia`), then
lists `mailFolders/{id}/messages` (`$filter=receivedDateTime ge` the since
day, `$select=id,from,receivedDateTime,parentFolderId`, following
`@odata.nextLink` on Graph's own host only) with immutable ids, so a moved
mail keeps its reference; a folder is matched by its path (INBOX in any
case), never including its child folders. Both list their folders or
labels for the settings (`email.FolderLister`). A 429 fails the account
(`email.unreachable`), its mail held until the next pass. Reading goes through the optional `email.SessionReader`
capability (one login per account per pass, `ReadSession`), else `Get`
per mail. A mail gone since the listing (`email.message_not_found`,
`email.invalid_message_id`) or unreadable is skipped; a failure of the
connection or the credentials fails the account. Each source lists its
window — its included folders but the excluded ones, since its earliest
`since` — and a mail is kept when one source of the account keeps it
(`scope.KeepsEmail`, pure: exclusion wins, an address or an `@domain`
lowercase, the since at the start of the day in UTC, INBOX in any case
(`scope.Folder`)), before it is read: an excluded sender never reaches the
embedder. `scope.Filter` applies the same rules at search time (an
`@domain` filters on `sender_domain`; an include of addresses and domains
is two clauses). A mail's text (`email.IndexText`) is a header block (From,
To, Cc, Subject, Date, each on one line) and its body, HTML turned into
text, without quoted replies (`>` lines, "On … wrote:" attributions, the
Gmail and Thunderbird quote containers, a `blockquote type="cite"`, the
history Outlook puts under its reply header — `From:`/`Sent:` in the
text, `appendonsend`/`divRplyFwdMsg` in the HTML — or an "Original Message"
line) nor what follows a `-- ` line. A forward (its subject, or a forward
marker outside the quotes) keeps the forwarded message.

The attachments of the kept mail are items of the feed too (E24-6, ADR 0068
§ Attachments), through the optional `email.AttachmentReader` capability:
`Attachments(id)` describes them (`AttachmentPart{Index, Name,
ContentType, Size}`, `Index` their 1-based rank, `Size` the decoded size
estimated from what the server announces) and `ReadAttachment(id, index)`
reads the decoded bytes of one. An inline part (an image of the HTML body)
is not an attachment. The IMAP adapter describes them from `BODYSTRUCTURE`
(three quarters of a base64 part's size) and reads one with
`BODY.PEEK[<part>]`, never the whole message, over one session per list or
read (`email.AttachmentSession`); Gmail from the parts of `format=full` and
`messages.attachments.get` (or the part's own data); Outlook from
`/messages/{id}/attachments` (`fileAttachment`, not `isInline`) and the
attachment's `contentBytes`. An attachment's reference is its mail's then
`#<index>` (`email.AttachmentRef`, `SplitAttachmentRef`; `email.read` opens
the mail of such a reference), its metadata the mail's: the scope rules
treat it as its mail, and it is forgotten with it. Only a mail new to the
index is asked for its attachments, once, at the listing (kept for the
read of the pass); the attachments of an indexed mail are listed from the
index, and read again only when the mail's metadata changed; an error
describing them that does not say the mail is gone fails the account. The
read hands a mail's attachments before the mail (both sessions open), so a
mail in the index has them all recorded and a pass stopped in between lists
the mail, and each attachment once, again. The feed hands
each one to the indexer as a `KnowledgeSection.Document`
(`KnowledgeDocument{Name, MediaType, Size, Bytes}`): the indexer checks its
type (the extension of its name, else of its media type) against
`knowledge.email_attachments.types` and `Size` against
`knowledge.email_attachments.max_mib` before it calls `Bytes`, then the
bytes; it reads a document's text through the same path as a document of an
indexed folder (`extract`: the router, the limit of extracted text, the
failures, the page or chapter) and a plain-text one as a text file, its
chunks carrying the mail's metadata. A skipped attachment (over the size, a
type left out, no module, its text not read) is counted in
`AccountProgress.Skipped` (`skipped`) — an attachment is listed
`Attached`, so `total` and `done` count the mails only —, listed in
`Progress.Failed` unless
the limits left it out, and recorded in the index with no chunk under a
fingerprint marked `skipped:`, so the next pass lists it again and, while
it remembers why (until `Retry` or a restart, as a failed document), counts
it without reading it.

`Chunk` keeps paragraphs together up to 1,200 characters, starts a chunk at
each Markdown heading and cuts a longer paragraph at a space. Every change
of `Progress` (`idle`, `indexing` with the current file, `failed` with an
error code) is emitted as `knowledge:progress`. `Start` runs a pass at once, then on `Trigger` (every
change of the settings) or every five minutes. `Trigger` cancels the running
pass, which read the old settings: a removed source is not read further and
nothing more is sent to an embedder the user left; what the old embedder
returns after the change is not stored, and the next pass starts at once. The composition root
(`cmd/assistant/knowledge.go`) assembles the index, the chosen embedder, the
guard's protected zones, the email module's feed, the limits of the
documents and of the attachments (a change of them, of the reader of documents or of the
consents calls `Retry`) and the events, starts a
pass when a save changes the email sources or the email module's accounts
too, and stops the indexer before it closes the index.

### Local sources

[ADR 0066](../adr/0066-local-sources-in-the-index.md) extends the index to
documents and to Kleia's own content (epic E25).

- **Documents.** A `.pdf`, `.docx`, `.xlsx`, `.pptx`, OpenDocument
  `.odt`, `.ods`, `.odp` (routed as `office`, E25-8) or `.epub` (routed as
  `ebook`, ADR 0067) of an indexed folder is read through `fsguard`, then
  its text comes out of the
  `document_analysis` router (`docrouter.FromSettings`, ADR 0057): a remote
  module reads it only with the attachment consent (`documents.consented`),
  otherwise the route goes on, and a document no module reads is reported
  `document_analysis.not_configured`. Its own limits are the settings keys
  `knowledge.max_document_mib` (32, checked by `stat` before any read) and
  `knowledge.max_extracted_text_mib` (4); over a limit, the document is
  skipped whole. The fingerprint is the SHA-256 of the file's bytes, so an
  unchanged document is never extracted again.
- **Pages.** `ports.KnowledgeMeta.Page` (1-based, 0 for none) is a column
  of `knowledge_chunks` and a payload field of a Qdrant chunk point, not a
  filter; a chunk never spans two pages, and a `knowledge.search` result
  shows its page.
- **Chapters.** A book's text is its chapters
  ([ADR 0067](../adr/0067-epub-through-the-toolkit.md)): the indexer chunks
  chapter by chapter, and `ports.KnowledgeMeta.Chapter` (the chapter's
  title, `""` for none) is a column of `knowledge_chunks` and a payload
  field of a Qdrant chunk point when not empty, not a filter; a
  `knowledge.search` result gives it (`chapter`, and `chapter «Title»` in
  the model's text).
- **Failures per file.** `Progress.Failed` lists up to 100 files (reference,
  code, parameters) and `Progress.FailedCount` counts them; they are kept in
  memory and not retried while the bytes, the reader of documents and the
  consents are unchanged: `cmd/assistant` calls `Indexer.Retry` when a
  save changes the reader, a consent, the toolkit's address or trust, or a
  limit. Their codes are
  `knowledge.document_too_large` (`{limit}` in MiB, for both limits),
  `knowledge.document_encrypted`, `knowledge.document_unreadable`,
  `knowledge.document_no_text`, and the router's
  `document_analysis.not_configured` and `document_analysis.too_large`.
  A failure of the module itself stops the pass like an embedder's.
- **Kleia's own content.** Notes, conversations and memory are each a
  `ports.KnowledgeFeed` of the knowledge module (`knowledge.Notes`,
  `knowledge.Conversations`, `knowledge.Memory`: items with the SHA-256 of
  their text as fingerprint, sections read over the store's port),
  registered by `cmd/assistant` in `Deps.Content`. Such a feed ignores the
  rules of its sources and lists nothing while no scope includes its kind,
  so the pass forgets what it indexed; a store that cannot be listed holds
  what is indexed, and an item that cannot be read is skipped (counted
  done). A pass lists them before the files, forgets the items they no
  longer list, and indexes them before the files. A store decorator (`knowledge.IndexedNotes` for the notes,
  `knowledge.IndexedMemories` for the memory, given to the memory module
  and to `MemoryService`) calls
  `Indexer.Nudge()` on a write — it queues a pass and never cancels the
  running one, unlike `Trigger` — and forgets an item's chunks at once on a
  delete, after `Indexer.Deleted` so that a running pass which listed the
  item does not store it again; the periodic pass catches the rest.
- **Conversations and incognito.** `knowledge.Conversations` indexes a
  conversation exchange by exchange (user and assistant text, dated by the
  user's message) once quiet for one rescan interval: a conversation updated
  more recently is listed as `KnowledgeItem.Later`, which the pass leaves as it is
  indexed (neither embedded nor forgotten). Saving does not nudge; the
  decorator `knowledge.IndexedConversations`, given to the attachments
  keeper that deletes conversations, forgets a deleted one at once. An
  incognito conversation is never indexed: `ports.Conversation.Incognito`
  is set at creation by `history.History` whenever incognito is on, and
  persisted (sticky, like the tainted state) when the History switch is off;
  no memory is saved during one. The migration adding the column cannot know
  the conversations an earlier version kept: they read as not incognito, a
  limit the user guide states. A conversation that cannot be loaded is
  listed as later, never forgotten. `KnowledgeClause.ExceptRefs` keeps the
  current conversation out of its own results: `knowledge.search` fills it
  from `command.InvocationFrom` for the `conversation` clauses, and both
  stores apply it before fusion (SQLite `ref NOT IN`, Qdrant `must_not`). A
  result carries its `date` (YYYY-MM-DD), which the model reads next to the
  conversation id.
- **Consent.** Adding Notes, Conversations or Memory to a scope asks for
  confirmation when the embedder or the store is remote.

### knowledge.search

`knowledge.NewSearch` is the `knowledge.search` tool (`query`, optional
`limit` up to 20, default 5), wrapped by `Core.Wrap` and registered by the
built-in catalog as the `knowledge` module, on by default. It embeds the
query (`EmbedQuery`) with the embedder of the settings and searches the
index by vector and keyword; with no embedder chosen it fails with
`embedding.not_configured`, whatever the index holds; if the query cannot
be embedded, or the index
is being rebuilt for another model, it searches by keyword only and says
so. The model reads numbered passages under their file
(`1. /path/file.md (passage 2)`); `Output.Data` is `knowledge.Results`
(`query`, `results[]` with `kind`, `source`, `chunk`, `text`, `score`) for
the result view. An empty index tells the model where the user adds sources.

It searches one scope (ADR 0064), which `SearchDeps.Scope(ctx)` resolves
from the call's context, never from its arguments: the schema has no scope
argument and refuses any other (`additionalProperties: false`), so the model
neither names, reads nor changes it. `cmd/assistant` wires
`knowledge.ConversationScope` (E26-8): the conversation of the call's
`command.Invocation` (a sub-agent's calls carry its parent's), its settings
read through `History.Settings()`, and `scope.ForConversation` — the scope
the settings name (`ConversationSettings.Scope`) while it exists, else the
default scope (`scope.Active`). A
scope deleted since falls back to the default; settings that cannot be read
refuse the search (`command.conversation_settings_unavailable`) rather than
widen it.

It is `ReadOnly` and `Untrusted`: the passages are file content anyone may
have written, so a result taints the conversation and shows the
contamination banner. `knowledge.Defaults()` makes it Automatic under the
user's rules: it reads only what the user chose to index, like `files.read`.

### Settings section

`KnowledgeService` (`internal/adapters/wails`) is the "Semantic search"
section of the settings: `Get` (the sources with their kind — folder, file
or missing — and what the index holds of each, the embedder, the
OpenAI-compatible providers and whether they are remote, the progress and
the vector store), `Choose` (the native
picker of files and folders, `Desktop.PickFilesAndFolders`), `AddSources`,
`RemoveSource`, `SetEmbedder` and `TestEmbedder`. Each change is saved to
the configuration file and asks the indexer for a pass. `AddEmailSource`
adds an email source; a save refuses, after `scope.Validate`, an email
source it adds or changes whose account the settings do not declare
(`scope.ValidateAccounts`, `knowledge.unknown_account {account}`), while an
unchanged one on a removed account still saves (ADR 0068 § Validation);
`config.yaml` itself never checks accounts. `SetEmbedder` and `TestEmbedder` take the
provider `kleia_toolkit` (the toolkit's address and trust for the consent,
its id alone for the probe; offered apart as
`KnowledgeView.toolkit` with its `remote` flag), whose model may be left
empty for the toolkit's. `SetEmbedder` never
calls the provider: choosing a remote one (`ports.LeavesMachine`)
stamps `ConsentedAt` from the injected clock (`KnowledgeDeps.Now`), kept
while the same provider and model are saved again, and a change of provider
logs `provider choice changed` (`capability`, `from`, `to`: provider ids,
`none` for no embedder). `TestEmbedder` saves nothing: it probes the
model of the form (`KnowledgeDeps.Probe`: in the composition root,
`embedder.Probe` for a provider, the gateway's `Embeddings.Model` through
`toolkitgrpc.Client.ProbeEmbeddings` for the Kleia toolkit, which refuses a
model the gateway does not serve) and returns `{dimensions}`, or
`knowledge.embedder_dimensions_mismatch` (`expected`, `actual`) when the
form gave another size. Its refusals are codes:
`knowledge.invalid_source` (`path`), `knowledge.invalid_embedder` (per
field), `settings.unknown_provider`.

The section of the interface (`features/settings`, `KnowledgeSection`)
follows the `knowledge:progress` events, offers no embedder until the user
chooses a provider (a failed pass shows `embedding.not_configured`, which
points to this section), warns when the chosen provider is remote, tests a provider's model (**Test**: the size
found fills an empty size field, a refusal shows its translated code), and
asks to confirm a change of engine, which reindexes everything. Under the
indexing, **Not indexed (n)** lists the files of `Progress.Failed` by
name, each with the message of its code.

## Kleia toolkit gateway

The self-hosted toolkit ([ADR 0065](../adr/0065-self-hosted-toolkit.md)) is
reached through one gateway, `cmd/toolkit-gateway`, over gRPC
([ADR 0084](../adr/0084-toolkit-gateway-over-grpc.md)). Choosing
`kleia_toolkit` for a capability always means gRPC, loopback included.

```mermaid
flowchart LR
  desktop["Kleia<br/>toolkitgrpc.Client"] -- "gRPC (h2c / TLS)" --> server
  subgraph gw["cmd/toolkit-gateway"]
    server["toolkitgrpc/server<br/>auth · log interceptors"] --> core["internal/gateway<br/>Identities · Upstreams"]
  end
  core -- "ports.Embedder" --> llama["llama-server"]
  core -- "gateway.Index (qdrant adapter)" --> qdrant["Qdrant (gRPC)"]
  core -- "ports.TextExtractor" --> docling["docling-serve"]
  core -- "ports.TextExtractor (EPUB)" --> pandoc["pandoc-server"]
  core -- "ports.Transcriber (remotetranscriber)" --> speaches["speaches"]
  core -- "JobStore · JobEvents · Uploads" --> redis[("Redis")]
  core -- "UploadFiles" --> dir[("upload folder")]
```

- **Contract.** `proto/kleia/toolkit/v1/`, one file per service
  (`toolkit.proto`: `Toolkit.Info` and the keyed `Toolkit.CheckKey`, which
  reaches no upstream; `embeddings.proto`: `Embeddings.Embed`
  and `Embeddings.Model`; `uploads.proto`: `Uploads.Begin`, `Append`,
  `Status`, `Abort`; `documents.proto`: `Documents.Submit`;
  `transcription.proto`: `Transcription.Submit` and the `Transcript`;
  `jobs.proto`: `Jobs.Watch`, `Cancel`, `Ack`), plus the standard `grpc.health.v1`.
  `google/rpc/status.proto` is vendored for `Watch`'s error event, never
  generated (its Go code is genproto's). `task proto`
  generates `pkg/toolkitpb` (committed) with `buf` and the plugins pinned as
  `go tool` directives; `task lint` runs `buf lint`, fails on drift and runs
  `buf breaking` against `origin/main`.
- **Health route.** Beside gRPC, the gateway serves one HTTP route and
  only one, `GET /health` (ADR 0097), on a port of its own
  (`KLEIA_TOOLKIT_HEALTH_LISTEN`, `:8766`): `200` or `503` and each
  upstream's status, without a key. `internal/adapters/toolkithttp` is
  its adapter, over `Gateway.Health`, which runs the `HealthProbe`s
  `cmd/toolkit-gateway` builds for the configured upstreams (once per 5
  seconds at most). Any other path is `404`.
- **Core.** `internal/gateway` imports only the standard library,
  `internal/ports` and `internal/errcode` (depguard). `Identities` resolves
  the presented key (`SingleKey`: no key, or one compared in constant time;
  every accepted caller is `DefaultIdentity`, never derived from the key).
  `Upstreams` holds one port per capability, nil when the environment
  configures none (`ErrNotConfigured`, `settings.provider_unsupported`). The
  gateway serves one embedding model; `Embed` refuses another, and
  `EmbeddingModel` measures its dimensions once on the fixed probe text
  `kleia`. `LoadConfig(getenv)` reads `KLEIA_TOOLKIT_LISTEN` (`:8765`),
  `KLEIA_TOOLKIT_API_KEY` (32 characters or more, or the gateway does not
  start), and each upstream from `KLEIA_TOOLKIT_<UPSTREAM>_URL`
  (`KLEIA_TOOLKIT_EMBEDDINGS_URL`, `KLEIA_TOOLKIT_EMBEDDING_MODEL`,
  `KLEIA_TOOLKIT_DOCLING_URL`, `KLEIA_TOOLKIT_PANDOC_URL`,
  `KLEIA_TOOLKIT_SPEACHES_URL`, `KLEIA_TOOLKIT_TRANSCRIPTION_MODEL`), Redis
  (`KLEIA_TOOLKIT_REDIS_URL`, which `cmd/toolkit-gateway` requires), the
  upload folder (`KLEIA_TOOLKIT_UPLOAD_DIR`) and the jobs' limits.
- **Uploads and jobs** (E45-3). `Upstreams.Documents` and `Books` are two
  `ports.TextExtractor`s; the core routes `ports.EPUBMediaType` to Books.
  The core's own ports: `JobStore` (the record, keyed
  `job:{identity}:{job_id}`, with its stored failure: code, params and
  sentinel name; the Redis adapter keeps the keys of the queued and running
  ones in a set, so `Unfinished` never reads a result), `JobEvents` (each job's state changes, a capped Redis
  stream whose ids are Watch's opaque cursors), `Uploads` (a session:
  owner, size, SHA-256, confirmed offset, receiving or verified) and
  `UploadFiles` (the bytes, one preallocated file per server UUID;
  `Usage`, the disk budget, is the sum of the sizes, never stored). The
  Redis adapters are `internal/adapters/redis`, the folder
  `internal/adapters/uploaddir`. `BeginUpload` checks the 100 MiB limit and
  the budget under one lock; `AppendUpload` is idempotent by offset and
  checks the SHA-256 on the Append that completes the size; `AbortUpload`
  deletes an upload the client gave up before its Submit (kept while a
  queued or running job reads it);
  `SubmitDocument` accepts a verified upload and a client job id
  (`ParseJobID`, a canonical UUID); a known id returns the job, requeues it
  when lost, and is `AlreadyExists` over another upload; a Submit refused
  as busy deletes its upload. One bounded
  in-process FIFO per upstream with its workers and timeout
  (`KLEIA_TOOLKIT_<DOCLING|PANDOC>_WORKERS`, `_QUEUE`, `_TIMEOUT`: 1 or 2,
  16, 300 s); a full queue or a spent budget is `settings.provider_busy`.
  The state machine (queued → running → succeeded | failed | canceled,
  queued → canceled, queued | running → lost at boot only, lost → queued
  through Submit) refuses any other change (`ErrInvalidTransition`,
  logged). The upload is deleted as soon as the upstream answered; the
  record and its result keep a 15 min TTL until `Ack`; every key has a
  TTL. `Run` first moves every job a previous process left queued or
  running to lost, then sweeps the files with neither a session nor an
  unfinished job (at boot, then every 5 min) and starts the workers.
  `Watch` sends the current state, the changes after a cursor, a progress
  keepalive every 30 s and the outcome; a result over 64 MiB is
  `document_analysis.too_large`, never cut.
- **Transcription** (E45-4). `Upstreams.Transcriber` is the remote
  transcriber on speaches (no ffmpeg, no key, no HTTP timeout: the job's
  context sets it), serving one model (`Upstreams.TranscriptionModel`).
  An upload carries a purpose (`PurposeDocument`, `PurposeAudio`) set by
  `BeginUploadFor` and kept with the session: it picks the limit (100 MiB,
  or `Limits.AudioBytes`, `KLEIA_TOOLKIT_AUDIO_MAX_BYTES`, 256 MiB:
  `transcription.file_too_large`), a capability the gateway does not
  serve is refused at Begin, and a Submit over the other purpose is
  `ErrUploadPurpose` (`FailedPrecondition`). `SubmitTranscription(ctx,
  jobID, uploadID, language, model, maxDuration)` refuses a model it does
  not serve and shares `submit` with `SubmitDocument`. Each queue runs a
  `run` function of its upstream; speaches' queue
  (`KLEIA_TOOLKIT_SPEACHES_WORKERS`, `_QUEUE`, `_TIMEOUT`: 1, 16, 115 min)
  calls `Transcribe` with the job's language and `MaxDuration`, whose check
  on the answer drops the text of a recording too long
  (`ports.ErrAudioTooLong`, kept by its registry name). The record keeps the
  transcript (`Job.Transcript`) until `Ack`; `Watch` sends it as the
  `Transcript` event. A job past its queue's timeout is
  `settings.provider_timeout` {id, capability}.
- **Server** (`internal/adapters/toolkitgrpc/server`): translation only. Its
  interceptors read `authorization: Bearer <key>` (health, reflection and
  `Toolkit.Info` exempt) and log the method, the code, the duration and the
  identity, never a text.
- **Errors** (`internal/adapters/toolkitgrpc/wire`): a coded error leaves
  as a status with an `ErrorInfo` (domain `kleia.toolkit`, reason the code,
  metadata its params and the name of a port sentinel from a fixed
  registry) and comes back as the same coded error wrapping the same
  sentinel: `errors.Is` and `embedder.Code` work unchanged on the desktop.
  A transport failure is the capability's unavailable sentinel;
  `Unauthenticated` (the gateway's key refused) is
  `settings.provider_unauthorized` {id: `kleia_toolkit`}; an outdated
  gateway travels as `FailedPrecondition` with `settings.toolkit_outdated`
  and the sentinel `toolkit.outdated`.
- **Client** (`internal/adapters/toolkitgrpc`): one connection per
  (toolkit address, SHA-256 of the key), TLS for `https://`; `Embedder`,
  `ProbeEmbeddings`, `CheckKey`, `DocumentModule`, `TranscriptionSender`,
  `Health`, `Info`. The composition root
  builds one, with the keychain (`Options.Secrets`), and closes it at quit.
  Every keyed RPC goes through one resolver, `keyed(ctx, t)`, which reads
  the key from the keychain at each call (E45-2): no key fitting the
  address (`ToolkitSettings.KeyFits`, the host it was saved for) sends
  none; a key over http off loopback (`KeyTransportAllowed`) is
  `settings.insecure_transport` with nothing dialled; a key missing from
  the keychain `settings.provider_key_missing`, a keychain failing
  `settings.keychain_unavailable`; otherwise the call carries
  `authorization: Bearer <key>`. A new address or key retires the previous
  connection, closed once no call uses it (a call never sees its connection
  closed under it); the client never keeps the key, and `Health` and `Info`
  never read the keychain. A call failing as `Canceled` is
  `context.Canceled` only when its own context is done
  (`wire.FromStatus(ctx, …)`), the capability's unavailable sentinel
  otherwise.
- **Jobs on the desktop** (E45-3): the job flow (`runJob`, shared by the
  long capabilities, every RPC through `keyed`, the Watch stream included)
  uploads in 4 MiB chunks and resumes from the confirmed offset after a
  transport failure, submits under a UUIDv7, watches and reconnects from
  the last cursor (backoff from 1 s to 30 s), submits again at most twice a
  job lost or gone (a new upload when the upload is gone or corrupted),
  fails at once when busy, gives up after 90 s without a message
  (`settings.provider_unreachable`) or past its capability's cap, 30 min
  per document, twice the duration limit per recording (two hours
  without one) (`settings.provider_timeout` {id, capability}, which the
  interface words for a recording through its `§transcription` context), cancels the job when its caller gives up (and aborts an upload it gives up
  before its Submit),
  and acknowledges the result.
- **Index** (E45-5): `index.proto`'s `Index` service mirrors
  `ports.KnowledgeIndex` plus `Check`; `Upsert` is a client stream (the
  source, then batches of at most 4 MiB), written once at its end, at most
  64 MiB (`gateway.Upsert`): a broken stream writes nothing. Every call is
  keyed (`keyed(ctx, t)`; a key that cannot be sent is the store's,
  `ports.ErrKnowledgeStoreKey`) and carries the installation id in the
  metadata `kleia-installation`; one
  missing, repeated or not a canonical UUID is `knowledge.store_rejected`
  before the core is called. `Gateway.IndexFor` derives the collection,
  `<base>-<installation>` for `default`, `<base>-<identity>-<installation>`
  otherwise, and opens it once through `Upstreams.Index(collection)` (the
  Qdrant adapter, BM25 computed there; `KLEIA_TOOLKIT_QDRANT_URL`,
  `_API_KEY`, `_COLLECTION`, base `kleia`); `cmd/toolkit-gateway` closes
  every index after the server stops. No message names a collection; the
  logs carry the identity, never the installation or the collection. On the
  desktop, `toolkitgrpc.Client.Index`/`StoreIndex`/`CheckIndex` read every
  failure as the store's: a gateway with no index (`Unimplemented`) is
  `knowledge.store_not_hosted {id: kleia_toolkit}`, never the local index.
- **Revision check** (E45-6, `toolkitgrpc/revision.go`): the client needs
  `RequiredAPIRevision` (1), its own constant. Every connection it dials
  carries a unary and a stream interceptor that, before any RPC other than
  `Toolkit/*` and `grpc.health.v1`, asks `Toolkit.Info` (no metadata) once
  per connection: older, or an `Info` the gateway does not know, is
  `settings.toolkit_outdated` {id, required, found} (wrapping
  `wire.ErrOutdated`) and the call is not sent; only a pass is kept, and an
  `Unimplemented` answer without `ErrorInfo` drops it. A new capability RPC
  gets the check by being called on a client connection, with no code of
  its own. `CheckRevision` serves the section's `outdated` state
  (`ToolkitDeps.Info`), checked after health and before the key.
- **Stack** (E45-7, ADR 0084 § Deployment). `compose.yaml` is the only
  file that defines the services and pins their images; it builds the
  gateway (`build/docker/Dockerfile.toolkit-gateway`, image
  `kleia-toolkit-gateway:dev`, `pull_policy: build`, the root
  `.dockerignore` as a fallback for its allow-list) and publishes it on
  `127.0.0.1:8765`, with no key. Everything else is reached on the compose
  network only, no port published: the upstreams, Redis (append-only file,
  `volatile-lru`, `requirepass`), and Qdrant under the `qdrant` profile,
  which the gateway uses when `KLEIA_TOOLKIT_QDRANT_URL` names it
  (`task toolkit:up` saves the profile and `http://qdrant:6334` into
  `.env`, which `docker compose` reads at every start); the
  uploads live on a volume. On a server, `compose.dokploy.yaml` is the
  Dokploy delta, deployed with `-f compose.yaml -f compose.dokploy.yaml`:
  the gateway alone joins the external `dokploy-network`, with hand-written
  Traefik labels (router `kleia-toolkit`, `Host(${KLEIA_TOOLKIT_DOMAIN})`,
  `websecure`, `letsencrypt`, service port 8765 with `scheme=h2c`), the key
  required, Qdrant always on (`profiles: !reset []`), and the gateway's
  `build` reset: the server pulls the image the `gateway-image` workflow
  publishes on Docker Hub after CI is green on `main`, named by
  `KLEIA_TOOLKIT_GATEWAY_IMAGE` (`pull_policy: always`). No secret has a
  default (`${VAR:?}`): `task toolkit:up` writes
  `KLEIA_TOOLKIT_REDIS_PASSWORD` into `.env` once; on a server the
  operator sets it, the key, the domain and the image in Dokploy's
  Environment tab. On a VM of its own (ADR 0093), `compose.vm.yaml`
  replaces the Dokploy delta: the same gateway delta, a Caddy service that
  ends TLS (Let's Encrypt) and forwards gRPC over h2c, and docling's
  replicas (`KLEIA_TOOLKIT_DOCLING_REPLICAS`) behind Caddy's
  `least_conn` balancer on `caddy:5001`, never published;
  `deploy/toolkit/setup.sh` installs Docker and the NVIDIA stack, writes
  `.env` (generated secrets, `COMPOSE_FILE`) and starts it. The script is
  idempotent and asks once for each setting it does not know (ADR 0094);
  `compose.vector.yaml` optionally adds Vector, which forwards every
  container's logs (Docker's socket, read-only) to an HTTP endpoint, Loki
  or Datadog.
  The acceptance scenarios of `features/toolkit/stack.feature` (`@network`,
  out of CI) run against either.

```mermaid
flowchart LR
  kleia["Kleia (desktop)"] -- "gRPC h2c, 127.0.0.1:8765" --> gateway
  kleia -. "gRPC over TLS, https://domain + key" .-> traefik["Traefik (Dokploy)"]
  traefik -. "h2c :8765, dokploy-network" .-> gateway
  kleia -. "gRPC over TLS, VM (ADR 0093)" .-> caddy["Caddy (compose.vm.yaml)"]
  caddy -. "h2c :8765" .-> gateway
  subgraph stack["compose network (nothing published but the gateway)"]
    gateway["gateway"] --> embeddings["llama-server"]
    gateway --> docling["docling-serve"]
    gateway --> pandoc["pandoc-server"]
    gateway --> speaches["speaches"]
    gateway --> redis[("Redis")]
    gateway --> qdrant[("Qdrant<br/>profile on loopback, always on a server")]
    gateway --> uploads[("uploads volume")]
  end
```

## Incognito mode

[ADR 0036](../adr/0036-incognito-mode.md) amends [ADR 0005](../adr/0005-command-model.md):
incognito may suspend the *recording* step of policy → Command → journal,
never the policy, the validation, the approval or the timeout.

`ports.Incognito` is the single place that knows whether incognito is on:
`State()` (`Active` plus the `Switches` in effect), `Activate`,
`Deactivate` and `Subscribe`. `internal/domain/incognito` implements it in
memory: the app always starts with incognito off, activation is never
written anywhere, and the switches are read from `ports.Settings.Incognito`
(`incognito: {audit_log, history, logs}` in the YAML, each `true` by
default) when incognito is turned on and frozen until it is turned off.
`ports/incognitotest` is the fake for tests.

The user acts through `IncognitoService` (`internal/adapters/wails`:
`State`, `Activate`, `Deactivate`, event `incognito:changed`). No tool is
registered for incognito: the model can neither read nor change it.

Each switch ("incognito disables this") is honoured by its own layer:

| Switch | Layer | Ticket |
|---|---|---|
| `audit_log` | audit journal (security core) | E15-2 (done) |
| `history` | conversation persistence | E15-3 (done) |
| `logs` | application logging | E15-4 (done) |

`command.Core` (`Deps.Incognito`, optional: nil means never incognito) reads
the state once per call when it records: with incognito on and `audit_log` in
effect it returns before building the journal entry, so nothing is written
and a journal failure cannot fail the call. Validation, policy, approval,
timeout and error codes are unchanged.

The logs switch (E15-4) is `internal/adapters/applog`: a `slog.Handler`
wrapping the base handler that reads `State()` on every call and discards
the record while incognito is on with `logs` in effect (the frozen switch,
never the live settings). `cmd/assistant` installs it as slog's default as
soon as the incognito instance exists and hands the same logger to the Wails
application (`wails.NewDesktop`), so Wails system messages follow it too.
`applog.Install` wraps a text handler on stderr, never
`slog.Default().Handler()`: that built-in handler writes through the `log`
package, which `slog.SetDefault` redirects back into the new default, and
the first record would deadlock. On the frontend, `shared/logging` is the only writer to the console (ESLint
`no-console`); `features/incognito/api` follows the `incognito:changed` event
(and reads the state at startup) and silences it.

Usage is still recorded while incognito is on (E15-5), and there is no cost
switch: the budget needs the spending. `cost.Tracker.Record` is the single
place where it is anonymised: with `cost.WithIncognito` (the same instance as
everywhere) and incognito on, the conversation is set to "" before
`ledger.RecordUsage`; provider, model, tokens, cost and time are unchanged, and
the budget check and its notification still run. `cost.WithIncognitoConversation`
(backed by `history.IsIncognito`, true for current and discarded incognito
conversations) anonymises a late record of a turn cancelled when incognito was
turned off. SQLite is untouched: the empty key groups into one
`ConversationCost{ID: ""}`, which `wails.CostService` sends as
`incognito: true` with no id, no title and never `deleted`. Only the monthly
budget exists; there is no daily budget.

The memory is not a switch: no memory is saved during an incognito
conversation, whatever the switches ([ADR 0066](../adr/0066-local-sources-in-the-index.md),
superseding ADR 0036 § Memory). `memory.New` takes the same `ports.Incognito`
and the conversations (`memory.Conversations`, the history): while
`State().Active`, or in a conversation created incognito (`Incognito`, kept
on disk when the History switch is off and reopened later), `memory.save`
stays offered, stores nothing and fails with `memory.incognito`; a
conversation that cannot be read refuses the save too. `memory.search`
still reads.

The history switch (E15-3) is `internal/domain/history`, the
`ports.ConversationStore` everything uses (sessions, the Wails services),
built in `cmd/assistant` over the SQLite store and `internal/adapters/memstore`
(an in-memory store). `Open` creates a conversation that is incognito iff
incognito is on with `history` in effect at that moment; the owner is
recorded at creation and fixed for life, so a later `Save` (the session
manager saves in a goroutine) goes where the conversation was created, not
where the mode is. Incognito conversations are never listed or searched, and
never written to SQLite. `History` also implements `ports.Incognito`:
`IncognitoService` toggles through it, and a change of mode discards the
incognito conversations (cancelling their running request through
`session.Manager.Cancel`; a late `Save` of a discarded conversation is
refused with `ErrConversationNotFound`), opens a new conversation in the new
mode and emits the `conversation:current` event with its id. A normal
conversation stays persisted as it was; nothing is persisted retroactively.

The settings of a conversation ([ADR 0069](../adr/0069-conversation-settings-and-policy-resolution.md),
E26-2) follow the same owner. `ports.ConversationSettingsStore` holds a copy
of the permission rules the user wrote and the conversation's own
instructions (the provider and the model stay columns of `conversations`).
SQLite keeps them in `conversation_settings`, one row per conversation,
deleted with it; `memstore` keeps those of an incognito conversation in its
entry, gone when the conversation is discarded. `History.open` saves the copy
from `Deps.Defaults` (in `cmd/assistant`, a clone of
`config.Current().Permissions`, without the built-in defaults nor the
contamination settings) into the owner's store, also when an empty current
conversation is reused; a conversation without its copy is undone.
`History.Fork` copies a conversation's settings into its copy's owner store.
`History.Settings()` routes by owner: a discarded conversation is
`ErrConversationNotFound`, and one without settings (created before E26)
reads the user's current defaults with `found` false. They also hold the
conversation's search scope (`Scope`, a scope id, `""` for the default one,
column `scope` of `conversation_settings`, E26-8): a new conversation
chooses none; the user sets it through `ConversationSettingsService.SetScope`
(an unknown id is refused with `knowledge.scope_not_found {id}`), and `Get`
returns it with `scopeMissing` when that scope was deleted since (the
default applies; the scopes themselves are in `KnowledgeService.Get`).

At each message, `session.Manager` reads the conversation's instructions
through `Deps.Settings` (`History.Settings()`, E26-5) and appends them,
trimmed and under `session.InstructionsHeading`, to the system prompt after
the global prompt, the skills index and the scratchpad recall; read again at
every message, a change applies from the next one. Blank instructions or an
unreadable store leave the prompt unchanged. A sub-agent keeps its own fixed
prompt, and summaries their own: neither gets the conversation's
instructions.

The interface (E15-6) is `frontend/src/features/incognito`: `useIncognito()`
reads `State()` and follows `incognito:changed` (through `api/incognito.ts`,
the only place that subscribes), so the indicator shows the frozen switches,
never the settings. The feature exports `IncognitoControl` (header button,
`aria-pressed`), `IncognitoIndicator` (a region that `app/` mounts through
`Shell`'s `banner` on every screen; it also puts the `incognito` class on
`<html>`, which `shared/ui/theme/theme.css` turns into tinted chrome in light
and dark), `IncognitoAnnouncer` (an always-mounted polite live region) and
`useFollowCurrentConversation`, which `App` uses to show the conversation
announced by `conversation:current`. The three switches are edited in
Settings › Incognito: `SettingsService.SaveIncognito` saves that section only
and never touches the running mode.

## Skills

A skill is a folder of instructions and text resources the assistant loads
on demand ([ADR 0017](../adr/0017-skills.md)): a `SKILL.md` whose YAML front
matter gives `name`, `description`, and optionally `version` and
`allowed-tools`, then the instructions in Markdown.

- `internal/domain/skill` is the format: `Parse` checks the files of a
  skill (names, front matter, allowed resource types, limits) and returns
  it, or an error code: `skills.invalid_name` (`name`),
  `skills.missing_manifest`, `skills.invalid_manifest` (`field`),
  `skills.invalid_file` (`path`), `skills.too_large` (`limit`, `path`). It
  reads no disk.
- `ports.SkillStore` (`List`, `Get`, `Create`, `Update`, `Delete`,
  `SetEnabled`) is the port; its refusals add `skills.not_found` and
  `skills.duplicate` (`name`).
- `internal/adapters/skillfs` keeps one folder per skill in `skills/`
  under `appdirs.Dirs.Data` (a protected zone of the files module), and
  Kleia's state (`enabled`, `origin`, `source`, `imported_at`) in
  `skills/state.json`, never in the user's `SKILL.md`. Every call rereads
  the folder; a folder that breaks the format is not listed; a folder
  without state counts as imported and disabled. A skill is written to a
  hidden temporary folder then renamed, and an update swaps the old folder
  for the new one (a new name in the manifest renames it).
- At each message, `session.Manager` lists the skills and adds
  `skill.WithIndex` to the system prompt: one line per enabled skill, its
  name and description (on one line; an imported one is marked). With no
  enabled skill the prompt is unchanged and the tool `skills.load` is hidden
  from the model (neither offered nor run).
- `skills.load` (`internal/modules/skills`, a core tool wrapped by the
  security core, `ReadOnly`, automatic by `skills.Defaults()` under the
  user's rules) returns the instructions and the resource paths of an
  enabled skill, or one resource (`resource`). Refusals are codes in the
  result: `skills.not_found`, `skills.disabled` (`name`),
  `skills.unknown_resource` (`name`, `path`). `Output.Data` is
  `{name, resource?, origin}`. The journal entry's arguments name the skill.
- Provenance: a skill created in Kleia is trusted; loading an imported one
  sets `Output.External` (ADR 0012), so the conversation is tainted and
  side-effect tools ask again. `allowed-tools` changes no rule.
- A skill invoked from the composer (`ChatService.Send(id, text, skill)`)
  is preloaded: `session.StartWithSkill` → `agent.SendWith` runs
  `skills.load` right after the user's message, before the model is
  called, with `ports.CallerUser` as the caller, and adds the call and its
  result to the history like a call of the model.
- Budget: the agent passes each tool call what remains of the model's
  context window (`skill.WithBudget`, estimated like the summary, four
  characters per token); `skills.load` refuses a text larger than that
  with `skills.context_exceeded` (`name`, `tokens`, `remaining`).
  `ports.MessageUsage.SkillTokens` records, per model call, the estimate
  of the index plus the skills loaded so far; the chat shows it in the
  usage line. Incognito mode (E15) has no special case: a load is a tool
  call like any other.

## Sub-agents

The agent can hand a sub-task to a sub-agent that works in the background
([ADR 0059](../adr/0059-sub-agents.md),
[ADR 0061](../adr/0061-background-sub-agents.md), plan in
[Sub-agents](../design/subagents.md)). Three core tools share the running
sub-agents: `core.delegate {name, task, agent?, tools?, model?}` starts one and
returns at once, `core.subagent_wait {names?}` reads the answers of those
that ended, `core.subagent_stop {name}` stops one.

- `internal/modules/subagent` holds the tools. `subagent.New(tools, models,
  usage, sink, maxParallel, catalog)` takes the registry it is registered in, read on
  each call, a module-local `Models` (`Available`, `Discover`, `LLM`) that the
  provider catalogue satisfies, the cost tracker, the sink told the end of
  each sub-agent (`desktop.AgentSink()`) and the number at once, read at each
  delegation (`config.Current().SubAgents.MaxParallel`), and the catalog of
  agents it starts by name (see below; nil: none). `Handlers()` gives
  the three tools over one registry of running sub-agents, by conversation
  and name; `Handler.Cancel(conv, callID)` is the user's cancel of one, by
  its delegate call (E37-4, [ADR 0062](../adr/0062-running-sub-agents-in-the-interface.md)):
  it ends `subagent.cancelled_by_user`, the first stop code winning, and
  returns false once the sub-agent ended.
  `subagent.Defaults()` makes all three Automatic: they are `ReadOnly` and
  `Trusted`, and each call of a sub-agent has its own level.
- **The scope of the message.** `session.Manager` puts a `ports.TurnScope`
  in the context of each message (`ports.WithTurnScope`). `Go(ctx, callID,
  f)` runs `f` in the background on a context that carries the call's
  values and is cancelled when the message ends or is cancelled. Once the
  agent loop returned, the session closes the scope (cancel, wait) and
  writes each `ports.LateResult{Usage, Data}` back on the result of the
  call that started it (`conversation.SetLateResult`), before pricing and
  saving. The busy guard covers that wait. A closed scope refuses new work
  (`Go` returns false). Without a scope, or once it closed, a delegation
  fails closed.
- The sub-agent is an `agent.Agent` with a fixed system prompt
  (`subagent.System`), its own limit of `subagent.MaxTurns` (10) model calls,
  and an in-memory conversation with the parent's id and its taint at the
  time of the delegation, which starts with the task alone. It has no hub,
  summariser or skill index: the journal is the trace of its work. It works
  for `subagent.Timeout` (10 minutes) at most, the user's confirmations
  included; a wait lasts up to `subagent.WaitTimeout`, 30 seconds more. Once its loop returned it records its usage, emits
  `agent.SubAgentEnded`, stays readable by the wait until the message ends,
  then leaves its usage and its final state (`{"name","state","code"}`) for
  the delegate call. States: `running`, then `done`, `failed` (its code) or
  `stopped` (`subagent.stopped` by the stop tool, `subagent.cancelled_by_user`
  by the user,
  `subagent.stopped_answer_ended` at the end of the message, `tool.timeout`
  at its lifetime).
- At most the number of Settings › Sub-agents (`subagents.max_parallel`, 1
  to 8, 3 by default) work at once in a conversation. Over it a delegation
  is refused with `subagent.limit_reached`, in `Prepare` and again
  atomically in `Run`. A name stays taken until the message ends, unless its
  sub-agent ended and a wait read it.
- Its tools are an unexported wrapper of `agent.Tools`. It offers only the
  delegated subset and refuses any other tool as unknown. It runs each call
  through the registry on the parent's conversation, with the parent's chain
  followed by `ports.CallerSubagent` and the sub-agent's name, and the
  delegate call's id as `command.Invocation.CallID`, so the policy, the
  approvals, the session grants and the journal apply as for the agent, and
  each confirmation (`ports.ApprovalRequest.CallID`, `callId` on the wire)
  lands on the delegate block. The agent sets `CallID` to the model's call
  id.
- Checks, in `Prepare` (so before any approval, ADR 0021) and again in
  `Run` (the offered models may change), each refused with `invalid_args`: a
  blank task, a name that is not a slug or is taken, a tool the agent does
  not have, `core.delegate`, `core.subagent_wait`, `core.subagent_stop`,
  `core.ask_user` or `memory.save` in the subset, a model that is not
  offered (the note lists the offered ids), and a remote model from a
  conversation on a local one (a model no longer offered counts as local).
- Without a model, the sub-agent runs on the conversation's model:
  `session.Manager` puts it in the context of the request
  (`session.WithModel`, read with `session.ModelFrom`). Without it the call
  fails; it never falls back to the default model. The model is discovered
  (`Models.Discover`) before the sub-agent calls it, so a model without
  tools is offered none.
- Taint: the wait's result raises `Output.External` when a sub-agent it
  returns became tainted or saw an untrusted result, so the parent
  conversation is tainted when the agent reads it, not before.
- The sub-agent's scratchpad is its own: an in-memory store passed through
  the context (`ports.WithScratchpadStore`), which the scratchpad tools
  prefer to the conversation's, dropped when the sub-agent ends.
- **The sink.** An `agent.Sink` may be called from several goroutines at
  once: the agent loop, the validations, and each sub-agent's end. The events
  of one goroutine keep their order; a sink that keeps state locks it.
  `SubAgentEnded` reaches the interface as `subagent_ended` (`subAgent
  {callId, name, status, result, untrusted, error, usage}`), possibly after
  the message's `finished`. `SubAgentStep{CallID, Name, Tool}`, emitted by
  the sub-agent's tools around each inner call (the tool, then "" once it
  returned, never its arguments), reaches it as `subagent_step` (`step
  {callId, name, tool?}`); it is never saved. The delegate call's data names
  the resolved model (`model`, `provider/model`).
- **The chat service.** `wails.ChatService.CancelSubAgent(conversation,
  callID) bool` reaches the module through the adapter's `SubAgents`
  interface (`Cancel(conv, callID) bool`), given by `wails.WithSubAgents`;
  without it, it cancels nothing. The click is not journaled.
- While its sub-agent works, the delegate block shows its name, model, step
  ("Thinking", "Awaiting your confirmation", or the tool's name) and a
  Cancel button; a cancelled one reads "Cancelled by you".
- The chat keeps a delegate block running until its `subagent_ended`,
  attaches a confirmation to the block of its `callId` and restores the
  prior status when it is answered; a reopened block reads its state from
  the delegate call's data. A wait is a plain line, `waiting for <names>`.
  The confirmation window renders the chain link `subagent:<name>` with the
  locale key `validation.subagent`, the name as data.
- **Agent profiles** (E39-1, [ADR 0063](../adr/0063-agent-profiles.md)). The
  pure package `internal/domain/agentprofile` parses a profile, Markdown
  with a YAML front matter `{name, description, tools, model?}` whose body
  is the prompt (`Parse`), and checks it against the assistant's tools
  (`Validate(p, known, forbidden)`); each refusal is an `agent_profile.*`
  code. `subagent.Catalog` (`Agents()`, `Agent(name) (Profile, error)`) is
  what the module reads, at each tool listing and each delegation;
  `Agent` refuses with the code of the reason (`subagent.unknown_agent`,
  `subagent.agent_disabled`); `subagent.NewCatalog`
  holds fixed profiles, checked against the never list only, and
  `subagent.Standard()` the embedded `agents/*.md` (research, review,
  summary), wired by `cmd/assistant`. With `agent`, the delegation refuses
  `tools` (`invalid_args`), an agent outside the catalog
  (`subagent.unknown_agent`) and one with none of its tools available now
  (`subagent.agent_unavailable`); the sub-agent gets those tools, the
  prompt `System` then the profile's, and the named model, else the
  profile's when offered and allowed, else the conversation's. The
  delegate call's data gains `agent`. The description appends one line
  `- <name>: <description>` per agent that can start: the handler is a
  `command.Describer`, whose `Describe()` `Command.Spec()` reads again at
  each call (name, schema and effects stay those `Core.Wrap` read), and it
  reads the tools offered through `registry.Offered()`, which reads no
  description (the registry reads the specifications outside its lock).
- **Agent switches** (E39-2). `ports.SubAgentSettings.Agents` (name →
  enabled; absent: on) is `subagents.agents.<name>.enabled` in the
  configuration file: only a switch off is written, a valid name outside
  the catalog is kept, a name that is not a valid agent name is a problem
  (safe mode). `cmd/assistant` gives the delegate
  `subagent.Switched(standard, switches)`, which reads the settings in force
  at each call: only the agents on are listed, one off is refused with
  `subagent.agent_disabled {agent}` in `Prepare` and again in `Run`. The
  settings service lists the standard catalog in `subAgents.agents`
  (`wails.WithStandardAgents`) and `SetSubAgentEnabled(name, enabled)`
  saves one switch, refusing a name outside the catalog with
  `subagent.unknown_agent`.
- **User agents** (E39-3). `ports.AgentStore` (`List`, `Create`,
  `Update(name, p)`, `Delete`) holds the user's agents, one profile per
  file; `ports.AgentProfile` is the profile type, aliased by
  `agentprofile.Profile`. `internal/adapters/agentfiles` keeps them in
  `<configuration folder>/agents/<name>.md` (folder `0700`, files `0600`,
  temporary file then rename), checks each file on load (format, name =
  file name, `subagent.Forbidden()`) and lists a file in error with its
  code. `cmd/assistant` gives the delegate
  `subagent.Switched(subagent.WithUserAgents(standard, store), switches)`:
  the standard agents, then the user's valid ones, read again at each call.
  The settings service (`wails.WithUserAgents(svc, store, tools,
  forbidden)`) lists them after the standard ones in `subAgents.agents`
  (`tools`, `model`, `prompt`, or `error {code, params}`), the tools one
  may get in `subAgents.tools` (the registry's now minus the forbidden
  ones), and saves with `CreateSubAgent`, `UpdateSubAgent` (the switch
  follows a rename) and `DeleteSubAgent` (the switch goes), checking on
  save against the tools now and the standard names
  (`agent_profile.duplicate_name`).
- **Drafting an agent** (E39-4). `subagent.Drafter` (`NewDrafter(models,
  usage, tools)`, `Draft(ctx, description)`) makes one call with no tool to
  the default model of `session.Models`, parses its JSON answer
  (`subagent.draft_failed` otherwise) and cleans it (eligible tools,
  offered model, slug name, limits) without validating it; the usage is
  recorded with an empty `ConversationID`. `wails.WithAgentDrafter` binds
  it as `SettingsService.DraftSubAgent(description)`, which saves nothing.
  It is a settings action, not a tool: it does not go through the Command
  ([ADR 0063](../adr/0063-agent-profiles.md)).

## CLI runner

`internal/modules/cli` runs programs installed on the computer for the
agent, through profiles ([ADR 0099](../adr/0099-programs-back.md),
restating [ADR 0053](../adr/0053-allowlisted-cli-runner.md)). A
`cli.Profile` names the binary, the variables of Kleia's environment it gets
(nothing else), a timeout, an output cap, the subcommands allowed with their
flags and their effect class (`read`, `write`, `destructive`), the
subcommands forbidden, and an optional `Refine` hook for what the format
cannot say. Each profile is a built-in module (`cmd/assistant/cli.go`,
`cliProfiles`), disabled by default and flagged `Privileged` in its
manifest; `Programs` lets the settings page say whether its binary is
installed (`ProgramCatalog`, through the locator). The gh and pandoc
profiles ship (`internal/modules/gh`, `internal/modules/pandoc`, below).
Beside the profiles, `cliModules` wraps the bash tool (below).

Each effect class present in a profile is a tool: `<id>.read` (`ReadOnly`),
`<id>.write` and `<id>.destructive` (`SideEffect`, `OnceOnly` for the
latter), all `Untrusted` with the source `cli`. `cli.Defaults(profile)` makes
a read automatic and the two others "to confirm", under the user's rules.
The tool's arguments are `{args: [...], cwd?}`: an argv, never a command
line.

`Prepare` and `Run` both match the argv against the profile: the longest
subcommand path, then every token a declared flag, its value or a positional
argument; anything else is refused with a `cli.*` code
(`cli.unknown_command`, `cli.forbidden_command`, `cli.flag_not_allowed`,
`cli.flag_value`, `cli.too_many_arguments`, `cli.wrong_effect`) and
`invalid_args`. The working folder and every path argument go through
`fsguard` (write for an output) and reach the program absolute. `Prepare`
gives the approval window the `command` view: `Details[explain.CommandDetail]`
is the command line as it will run (`cli.Display`, quoted for reading only),
which the light model may summarise (ADR 0070), with `folder` and `effect`.

`Run` finds the binary through `ports.BinaryLocator` (`execrun.Locator`:
`PATH`, then the package managers' folders, the path remembered once found;
a missing one is `cli.binary_missing`) and runs it through
`ports.ProcessRunner` (`execrun.Runner`): `exec` without a shell, the exact
environment of the request, its own session and process group (a job
object on Windows) killed on cancellation and at the end of the call, each
output capped. On macOS, where a process that calls `setsid` escapes a group
kill, `procsup` also follows every fork of the call (kqueue `NOTE_FORK`,
then a scan that links each process to its parent by the unique id macOS
never reuses and keeps across adoption by launchd) and, at the end, stops
the whole tree until a scan finds no new process, then kills it. The model reads `exit code: N`, then `stdout:` and `stderr:`, and
a line when the output was cut; a non-zero exit is a successful call. The
same locator and runner find and run the system `ffmpeg` of the
transcription.

`ports.Sandbox` (`internal/adapters/sandbox`,
[ADR 0099](../adr/0099-programs-back.md)) rewrites a `ProcessRequest` so the
program runs confined by a `ports.SandboxPolicy` (writable folders, hidden
protected zones, a private temporary folder, network on or off). It denies
by default. On macOS, `/usr/bin/sandbox-exec` runs a profile written for the
call: `(deny default)`, then process fork and exec, signals to its own
processes, file reads, writes in the writable folders, the temporary folder
and `/dev`, `sysctl-read`, the user and group database, and unix sockets
only in the temporary folder. The protected zones and `~/Library/Keychains`
are denied last. With the network on, it also allows outbound IP, the
resolver and certificate trust. On Linux, bubblewrap gets the root read-only
and every namespace unshared. `/run`, `/var/run` and `/tmp` become an empty
tmpfs, and a protected file is covered by `/dev/null`. Windows, and Linux
without `bwrap`, have none: `Available()` is false and `Wrap` returns
`ErrSandboxUnavailable`. The adapter's tests run the real sandbox against
escape probes (DNS, a unix socket, `launchctl`, `open`, `defaults write`, a
write outside the allowed folders).

The gh profile (`internal/modules/gh`, F16-3) reaches only the GitHub host
of its settings (`{"repos": [...], "host": "github.com"}`, ADR 0099 "gh
reaches only the GitHub host", audit K-2). Its `Refine` reads every value
that names a repository: `--repo`/`-R` and the positional of `repo view`
must be `OWNER/REPO` or an address on the host, the positional of a `pr` or
`issue` subcommand is a number, a branch or an address on the host. An
address is parsed with `net/url`: `http` or `https`, no user information,
no port, its host compared in lower case with the configured one (and, for
`gh api`, `api.github.com` beside `github.com`); anything else is
`gh.host_refused`. With an allowlist, the repositories named must match it,
a call that names none is `gh.repo_required`, and `gh api` runs only on a
relative `repos/OWNER/REPO/…` path of an allowed repository (no `.`, `..`
or escape); `repositories/…`, `graphql`, any other path and any address
are `gh.endpoint_refused`. `Refine` sets `GH_HOST` to the host of the
settings for each call (`cli.Call.Env`); Kleia's own `GH_HOST` and tokens
are never passed on, and `--hostname` is not a flag of `gh api`. `Refine` also classifies `gh api`
by its method, and `Inspect` turns gh's exit status 4 into
`gh.not_authenticated`. A tool of a profile reads in the thread by its
verb (`tool.action.gh.read`), with no object.

A failed handler can wrap an `errcode.Error`: `command.Result.Error` keeps
it, `agent.ToolCallFinished.Error` carries it, and the Wails tool event
sends it instead of `tool.failed`, so the tool block shows "gh is not
installed" rather than a generic failure. A successful one can keep facts in the
journal besides its metadata (`Output.Journal`, kept in
`JournalEntry.Facts`): the files an email carried, the level a permission
request asked for.

### Bash tool

`internal/modules/bash` is `bash.run` ([ADR 0099](../adr/0099-programs-back.md),
restating [ADR 0054](../adr/0054-bash-tool-sandbox.md)): a script the model
writes, run as `bash --noprofile --norc -c <script>` (bash found by the
locator), with the arguments `{script, cwd?}`. The module is privileged and
off by default (`bash.Manifest`); its settings are `network` and
`unsandboxed`, both off. The tool is `SideEffect`, `Untrusted` with the
source `cli`, and `OnceOnly`; `bash.Defaults` makes it "to confirm", so
every script asks and no session approval covers the next one.
`cmd/assistant` builds it on the runner's `cli.Deps` and
`sandbox.New(locator)`.

`Prepare` and `Run` both check the call: the working folder through
`fsguard` (an allowed folder, the first one by default), and that the
script can run. With no sandbox (`Available()` false) and `unsandboxed`
off, `Prepare` fails with `bash.sandbox_unavailable` before any approval is
asked, and `Run` again, since the settings may change while the user reads.
`Prepare` gives the `command` view `Details[explain.CommandDetail]` = the
whole script (which the light model may summarise, ADR 0070), `folder`,
`sandbox` (the sandbox's `Name()`, or `none`) and `network` (`on` or
`off`); the window shows `none` as "runs with all your rights".

`Run` makes a private temporary folder, removed after the call, and runs
the script with an environment of a few variables of Kleia's (home, user,
language, `PATH`, terminal, shell, time zone) and `TMPDIR` set to that
folder: no API key, no token. With a sandbox, `Sandbox.Wrap` confines it to
a `SandboxPolicy` of the allowed folders (writable), the protected zones
(hidden), the temporary folder and the `network` setting; a failed `Wrap`
is `bash.sandbox_unavailable` and nothing runs. With no sandbox and
`unsandboxed` on, it runs unwrapped. The timeout is five minutes and each
output is capped at 64 KiB. A successful call keeps three facts in the
journal (`Output.Journal`): `script`, `exit_code` and `output_bytes`, never
the output.

## Feature-based frontend

`frontend/src` is split into `app/` (shell and composition), `features/<name>/`
and `shared/`. The ESLint rule `kleia/feature-boundaries`
(`frontend/eslint-rules`) fails the lint on:

- an import between two features;
- a deep import into a feature instead of its `index.ts`;
- an import of `features` or `app` from `shared`;
- an access to the Wails bindings or runtime outside an `api/` folder.

Features compose in the shell. The conversation panel
(`features/conversation-panel`, E26-4) is a `PanelView` of the side panel
(`{ kind: "conversation" }`), opened by a control of the conversation
header next to the help, module, costs and file views. It follows the
active conversation and shows four tabs (shadcn `Tabs`, the last one
remembered in `localStorage`): the files the conversation wrote and its
attachments (`FilesService.ConversationFiles`, refreshed on
`conversations:changed` and at the end of a turn), its search scope, its
permissions (`ConversationSettingsService.Tools` / `SetToolLevel` /
`ResetPermissions`) and its settings (instructions, saved with a button).
It imports no other feature: `app/` passes it the model picker
(`ModelPicker` of `features/models`) and the opener of the file preview.

## Error codes at the Wails boundary

The backend never sends human text to the interface. Every error that
crosses the Wails boundary is a stable code of the catalogue
`internal/errcode` with string parameters; the frontend maps it to the locale
key `errors.<code>` (`frontend/src/shared/errors`).

- A bound method returns its errors through `fail(err)`, and `MarshalError`
  sends `{ "code": …, "params": { … }, "fields": [ … ] }` as the cause of the
  rejected call: the message itself is the code, never the Go text. Wails v3
  applies a service's own `ServiceOptions.MarshalError` to its methods, not
  the application's `Options.MarshalError`: every service is therefore bound
  through `bindable` (`Services.Bound`), and
  `TestEveryServiceIsBoundWithTheErrorMarshaller` fails on a service bound
  without it (E7-15).
- Events carry the same payload (`AgentEvent.error`).
- `wails.Classify` gives known domain errors their code; any other error
  becomes `internal` and is logged on the Go side. The agent loop's errors
  (cancellation, turn limit, model failure) get theirs from `agent.Code`, the
  mapping the failure markers use too
  ([ADR 0089](../adr/0089-failed-turns-and-resume.md)).
- The email errors are mapped by `email.ErrorCode(account, err)`, shared by
  every email service; in the inbox, each failing account is reported by its
  payload beside the others' messages.
- The catalogue is exported to TypeScript as the `Code` enum of the
  generated bindings. `TestCatalogueIsTranslated` fails when a code has no
  `en` or `fr` translation; an unknown code shows a generic message with the
  code and is logged.

| Error reaching the interface | Code | Parameters |
| --- | --- | --- |
| user cancellation (`context.Canceled`) | `cancelled` | |
| agent turn limit (`agent.TurnLimitError`) | `agent.turn_limit` | `max` |
| model provider refused the key, or none is saved (`ports.ErrModelUnauthorized`) | `model.unauthorized` | `provider` |
| model provider out of reach (`ports.ErrModelUnreachable`) | `model.unreachable` | `provider`, `reason` (`timeout` when the provider sent nothing in time, `ports.ErrModelTimeout`) |
| model provider limits requests (`ports.ErrModelRateLimited`) | `model.rate_limited` | `provider`, `retry_after` (seconds, when the provider sent it) |
| conversation too long for the model (`ports.ErrModelContextTooLong`) | `model.context_too_long` | `provider` |
| model unknown to the provider (`ports.ErrModelNotFound`) | `model.not_found` | `provider` |
| any other model provider failure (`agent.ErrModel`), logged on the Go side | `model.failed` | |
| provider connection test (`SettingsService.TestProvider`), a result's `error` | `model.unauthorized` / `model.unreachable` / `model.not_found` / `model.failed` | `provider` |
| unknown conversation (`ports.ErrConversationNotFound`) | `conversation.not_found` | `id` |
| unknown memory (`ports.ErrMemoryNotFound`) | `memory.not_found` | `id` |
| memory save during incognito (`memory.save`) | `memory.incognito` | |
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| malformed month (costs screen) | `costs.invalid_month` | `month` |
| no enabled email account (`email.ErrNoAccount`) | `email.no_account` | |
| email account not configured (`email.ErrUnknownAccount`) | `email.unknown_account` | `account` |
| mail server unreachable (`email.ErrUnreachable`) | `email.unreachable` | `account` |
| mail server refused the credentials (`email.ErrAuthFailed`) | `email.auth_failed` | `account` |
| secure connection to the mail server failed (`email.ErrTLS`) | `email.tls` | `account` |
| message gone from the server (`email.ErrMessageNotFound`) | `email.message_not_found` | |
| malformed message id or reference (`email.ErrInvalidMessageID`, `email.ErrInvalidRef`) | `email.invalid_message_id` | |
| account name outside lowercase letters, digits and `_` | `settings.account_id_invalid` | `id` |
| account name longer than 32 characters | `settings.account_id_too_long` | `id`, `max` |
| account name already taken | `settings.account_exists` | `id` |
| account edited but not configured | `settings.unknown_account` | `module`, `id` |
| account kind not declared by the module | `settings.unknown_account_kind` | `kind` |
| module whose accounts have no connection test | `settings.account_test_unsupported` | `module` |
| account of a connectable kind saved without a sign-in of its own | `settings.sign_in_required` | `id` |
| sign-in refused, or without the reading of the mail (`email.ErrSignInDenied`) | `email.sign_in_denied` | `account` |
| sign-in not completed in 5 minutes (`email.ErrSignInTimeout`) | `email.sign_in_timeout` | `account` |
| account not granted sending (`email.ErrSendNotGranted`) | `email.send_not_granted` | `account` |
| an email account the semantic search cannot index yet (no `email.IDLister`) | `email.indexing_unsupported` | `account` |
| an attachment of `email.send` over 20 MiB once encoded (`email.ErrAttachmentTooLarge`) | `email.attachment_too_large` | `name`, `size`, `limit` |
| the attachments of `email.send` over 20 MiB together (`email.ErrAttachmentsTooLarge`) | `email.attachments_too_large` | `size`, `limit` |
| an attachment changed or deleted since the approval (`email.ErrAttachmentChanged`) | `email.attachment_changed` | `name` |
| two attachments of one file name (without case) from a mail-app account (`email.ErrAttachmentNameTaken`) | `email.attachment_name_taken` | `name` |
| an email whose attachments are over its account's own limit: Outlook's 3 MiB `sendMail` request (`email.ErrAttachmentsTooLargeForAccount`) | `email.attachments_too_large_for_account` | `account`, `size`, `limit` |
| a saved email source names an account the settings do not declare (`scope.ValidateAccounts`) | `knowledge.unknown_account` | `account` |
| system keychain refused to store or delete a secret | `settings.keychain_unavailable` | |
| file preview refused: no allowed folder, outside them, protected zone (`fsguard`) | `files.no_folder`, `files.outside_folders`, `files.protected_zone` | |
| file preview: missing file, not a text file | `files.not_found`, `files.not_text` | |
| side panel: a file whose kind could run a program, not opened in its application (`FilesService.Open`) | `files.not_openable` | `name` |
| a files tool's path refused, on its result (`files.ErrRefused`) | `files.no_folder`, `files.outside_folders`, `files.protected_zone` | `path` |
| conversation export refused by the user's rules (`ChatService.Export`) | `conversation.export_refused` | `name` |
| conversation export not written (`ChatService.Export`) | `conversation.export_failed` | `name` |
| tasks view: unknown id (`todo.ErrUnknown`) | `tasks.not_found` | `id` |
| tasks view: invalid task or status (`command.ErrInvalidArgs`) | `tasks.invalid` | |
| notes view: unknown id (`ports.ErrNoteNotFound`) | `notes.not_found` | `id` |
| notes view: invalid title, update, query or base (`ports.ErrNoteInvalid`) | `notes.invalid` | |
| notes view: the note changed since the editor loaded it (`ports.ErrNoteConflict`) | `notes.conflict` | `id` |
| MCP server down (status of the settings) | `mcp.start_failed`, `mcp.handshake_failed`, `mcp.crashed` | `id` |
| MCP tool skipped (status of the settings) | `mcp.invalid_schema`, `mcp.name_collision`, `mcp.invalid_tool_name` | `tool` |
| MCP servers section: invalid field, duplicate or unknown id, secret without value | `mcp.invalid_server`, `mcp.duplicate_server`, `mcp.reserved_id`, `mcp.unknown_server`, `mcp.missing_secret` | `field`, `id`, `name` |
| dictation: empty recording, or its sound cannot be decoded (`ports.ErrAudioUnreadable`) | `dictation.unreadable` | |
| dictation: longer than the duration limit (`ports.ErrAudioTooLong`) or larger than the per-file limit | `dictation.too_long` | `limit` (minutes) |
| anything else | `internal` | |

A new code is added to `internal/errcode`, to `Catalogue()` and to both
locale files.

The model failure codes are also stored in the failure markers of the
saved conversations ([ADR 0089](../adr/0089-failed-turns-and-resume.md)): a
code string, once released, never changes.

**Model failures name their cause (F1-2).** An adapter wraps every failure
it returns or emits in a `ports.ModelError{Provider, Err}`: `Provider` is the
id of the provider in the settings (`Config.ProviderID`, set by the
catalogue), and `Err` wraps one of the `ports.ErrModel*` sentinels when the
provider's status, error type or documented message names the cause, in
front of the adapter's own error (`*anthropic.APIError`,
`*openai.StatusError`), which stays in the chain. A key missing from the
vault is a refused key, and nothing is sent. `agent.Code` maps the sentinels
to their codes with the `provider` param, and a rate limit's delay from
`ports.RetryHint` (the `Retry-After` header, in whole seconds rounded up);
anything else stays `model.failed` and is logged by `wails.Classify`. The
interface decides from the code: a refused key or an unknown model links to
the providers' settings and offers no "Retry", the other causes offer it.
The links of a code (`CODE_LINKS`, `shared/errors`) follow a notice too:
`CodeLinkButtons` renders them after an error and after each notice of the
thread, so `agent.tools_unavailable` (`model`), the notice of a model that
cannot use tools, links to the providers' settings (F1-8).
`retry.Wrap` retries transient failures before any content (E4-5); nothing
retries a turn without the user's click.

**Model clients time out (F1-3).** Every adapter the catalogue builds
(`build`, the discovery, `ListModels`) shares one HTTP client,
`modelhttp.NewClient()` (`internal/modules/providers/modelhttp`, not
`netguard`, which refuses the local servers): 10 seconds for the dial and
10 more for the TLS handshake (`ConnectTimeout` each, so 20 seconds at most
to connect), and a watchdog, `modelhttp.Transport`, that cancels the
request after 120 seconds without data in either direction
(`InactivityTimeout`), the wait for the response headers and the first token
included. Every byte of the request sent or of the response read rearms it
(activity is what the caller reads: a consumer that stops reading counts as
a stall); there is no overall limit, so a long answer whose chunks keep
coming is never cut. Both values are constants, not
settings, and local models get the same. A timeout is a
`ports.ErrModelTimeout`, itself a `ports.ErrModelUnreachable`: it never
wraps the cancelled context (which would read as the user's cancellation),
and a caller's own deadline (discovery) is left as it is; the listing's own
`catalog.ListTimeout` is reported as a timeout too (F1-4).
`agent.Code` adds `reason: timeout` to `model.unreachable`, a value stored in
the failure markers. The adapters report a timeout as not retryable, so
`retry.Wrap` returns it at once; the user retries the failed turn.

**Connection test of a model provider (F1-4).** `SettingsService.TestProvider`
lists the provider's models (no tokens spent) and classifies a failure with
the `model.*` codes of the turn (`ports.ErrModel*`, `agent.Code`); a ticked
model missing from the list is derived as `model.not_found` when read. The
last result per provider and its time are kept in memory for the session,
never in `config.yaml`, and dropped when the provider's address or key
changes; a result older than that change is discarded (generation per
provider). `catalog.ListModels` returns a `ports.ModelError` and no
`errcode` (an `errcode` wrap would hide the `model.*` code, `wails.Classify`
reading it first); the OpenAI-compatible adapter names the cause of a
listing failure like a model call's (`listFailure`: a missing or refused key,
a 404 of a wrong address, no answer, the listing's deadline). A failed test
is a result (`ProviderTestView.Error`), never an error of the bound method.
`SaveProviderKey` saves the key, then tests it and returns the result;
`RemoveProviderKey` deletes the key from the keychain and keeps the
provider's configuration (key reference, ticked models). The capability
providers (transcription, toolkit, Qdrant…) keep their `settings.provider_*`
codes.

Notifications follow the same rule: `ports.Notification` carries a code
(`ports.NotificationCodes()`) and parameters, translated by the frontend
under `notifications.code.<code>`. The native notification is written by the
frontend in the user's language and handed to `NotificationCenter.ShowNative`.

## Generated forms

Module settings, and the arguments of a tool without a dedicated
view, are forms generated from JSON Schema
([ADR 0009](../adr/0009-generated-forms-json-schema.md)).

- `internal/schemaform` checks the supported subset (refused at module load
  and tool registration with `form.unsupported_schema`), compiles the schema
  (Draft 2020-12, formats asserted) and turns validation errors into
  per-field errors `{ instancePath, keyword, params }`, carried by an error
  code (`command.invalid_arguments`, `settings.invalid_config`).
- The frontend renders them with `SchemaForm` (`shared/ui/form`): RJSF with
  ajv (`Ajv2020`), the `@rjsf/shadcn` theme with our `shared/ui` widgets.
  ajv and backend errors share the locale keys `form.error.<keyword>`.
- A secret field (`"format": "password"`) is saved to the keychain under
  `module/<id>/<pointer>`, the `/` of a nested pointer written `.`
  (`/smtp/password` → `module/<id>/smtp.password`), and never written to
  `config.yaml`.
- A module may declare account kinds
  ([ADR 0019](../adr/0019-module-accounts.md)): each account of
  `modules.<id>.accounts.<accountId>` is validated against the schema of its
  kind, and its secret field, a top-level property named with lowercase letters and
  digits, lives under `module/<id>/accounts/<accountId>/<field>`. An invalid
  account disables only itself.
- `wails.SettingsService` adds, edits and removes accounts for any module
  with account kinds (`AddAccount`, `UpdateAccount`, `DeleteAccount`).
  Saving validates the account against its kind (`module.ValidateAccount`),
  writes the typed secrets to the keychain first, then the account, secrets
  removed, to `config.yaml`: a keychain that refuses leaves the file as it
  was. An empty secret keeps the stored one. Removing deletes the secrets of
  every kind first, then the account. `AddAccount` gives the account its
  stamp ([ADR 0019](../adr/0019-module-accounts.md)); it is kept on update.
- The connection test (`TestAccount`) checks the account as typed, before
  it is saved. The module's `module.AccountTester` comes from the catalogue
  (`ModuleCatalog.Tester`, nil for a module without one); it sees the typed
  secrets through an in-memory overlay of the keychain that never writes.
  It is the user's own act, not a tool call: neither approved nor
  journaled. The email module's tester checks the reading (IMAP: login,
  `EXAMINE INBOX`) and the sending side (SMTP: `AUTH`, never `MAIL`) in
  parallel, each within `email.CheckTimeout` (20 s).
- An account kind may have a connect step
  ([ADR 0028](../adr/0028-account-connection-in-settings.md)): its
  `module.Manifest.AccountUISchemas` gives its identity field the widget
  `connect` and its token fields the widget `hidden`
  (`module.AccountConnectFields`). `ConnectAccount` validates the form as
  typed, those fields aside, and calls the module's
  `module.AccountConnector` (`ConnectorCatalog.Connector`) with the typed
  secrets; the identities it reports (address, fields filled in, secrets)
  are kept in memory under the module, the account and the kind, replaced
  by a new sign-in, dropped on Save, on `DiscardConnection` and after 10
  minutes; their secrets never reach the interface. Saving a connectable
  kind requires its configuration, secrets removed, to be a pending
  identity's, whose secrets are then saved as typed, or an existing account
  unchanged with its token stored; anything else is
  `settings.sign_in_required` and nothing is written. The connection test
  sees the pending secrets. On the frontend, `SchemaForm` takes the
  feature's extra `widgets`; the settings' `ConnectWidget` shows the
  address read-only, the sign-in button and its error, and Save stays
  disabled until signed in. The sign-in is the user's own act in the
  settings, outside the security core like the connection test; the tool
  calls on the account still go through it.
- A change of the settings reaches the module at once: the email use cases
  reread the settings on every call, and the email module's tools are
  registered and unregistered with the other built-in modules
  (`builtin.Catalog.Apply`, below).
- Built-in module labels are locale keys `modules.<id>.fields.<field>`;
  the fields of an account kind use `modules.<id>.kinds.<kind>.fields.<field>`
  and its name `modules.<id>.kinds.<kind>.label`. The help shown under a
  field, when it exists, is `<prefix>.help.<field>` beside its label
  (`modules.email.kinds.imap_smtp.fields.help.savesSentCopy`).
- Built-in modules are listed by `internal/modules/builtin`: enabling or
  disabling one in the settings registers or unregisters its tools at once
  (`Catalog.Apply`), from the next message, without a restart.

## Tool result views

A tool may return structured data for its view besides the text the model
reads ([ADR 0011](../adr/0011-structured-tool-results.md)).

- The handler fills `command.Output.Data`; the agent copies it into
  `agent.ToolCallFinished.Data` and `ports.ToolResultPart.Data`, on success
  only.
- The interface receives it as `data` on `ToolCallEvent` (live) and on
  `ChatToolCall` (reopened conversation); SQLite keeps it in the parts JSON
  under the `raw` key. Older rows have none.
- It never reaches a model: providers and the summary read
  `ToolResultPart.Content` only. The journal never records it.
- A tool that calls a model prices and records each call itself and
  returns them in `command.Output.Usage`, kept even when it fails
  ([ADR 0060](../adr/0060-tool-model-usage.md)); the agent copies them into
  `ports.ToolResultPart.Usage`. A sub-agent's calls come later, in the
  `ports.LateResult` the session writes on its delegate call's result
  before the save ([ADR 0061](../adr/0061-background-sub-agents.md)).
  SQLite keeps them in the parts JSON under `usage`, and the chat adds them
  to the answer's usage line, tagged with the call id (`CallUsage.callId`).
  The session never records them.
- `features/chat` exposes `ResultViews`: tool name → `(data, call) =>
  ReactNode`, passed to `ChatView` as `resultViews`. `app/` registers the
  views of each feature and binds their callbacks: `fileResultViews({ onOpen
  })` (a found file opens its preview in the side panel), `taskResultViews()`,
  `noteResultViews({ onOpen })`, and `websearch.search` through
  `app/toolResults.tsx`, which needs the query of the call. Each view lives in
  its feature, validates the data first, and returns `null` when it does not
  understand it: the tool block then shows the text.
- A view may show the live state rather than the state of the call: the
  views of `features/tasks` look the tasks of the call up in one copy of the
  task list shared by every mounted tasks view (the side panel too), fetched
  again on `tasks:changed`. "Open" on a note opens it in the notes panel,
  which asks before it drops unsaved changes (a guard the shell runs before it
  closes or replaces the panel).
- The data is untrusted when the tool's output is: views render plain text,
  and only `http`/`https` links are clickable, opened in the system browser
  through the feature's `api/`.

| Tool | Data | View |
| --- | --- | --- |
| `websearch.search` | `{"results":[{"title","url","snippet"}]}` | `WebSearchResults` (`features/websearch`) |

## Tool activity

Each tool call reads in the thread as an action: a verb and its object,
"Sent email · Q3 quote" (F1-8).

- A built-in tool declares how its calls read in its registry entry, never
  in what the model is offered: `command.Spec.Activity` (`Object`: the name
  of one top-level argument, or none). `Spec.ToolSpec()` does not copy it.
  `Core.Wrap` refuses an object that is not a top-level property of the
  schema of type string or array of strings: a typo fails at startup. A tool
  of an MCP server, a plugin or the toolkit declares none (nil): Kleia does
  not know it.
- The registry keeps the declarations apart from the registered tools:
  `Register` records the activity of each command, `Declare` records it
  without registering, and `UnregisterPrefix` leaves it. `builtin.New`
  declares every built-in module's tools, enabled or not, so a call of a
  module switched off still reads as an action when its conversation is
  reopened. A registered command without an activity forgets the
  declaration of its name: an MCP server named like a built-in module
  switched off (`email.send`) reads as an unknown tool, never as Kleia's
  own verb; the module enabled again registers its activities back.
- `Registry.Describe(name, arguments)` gives the object of a call, in one
  place: the declared argument, a string or strings joined with ", ", with
  its control and format characters dropped (bidi embeddings, overrides
  and isolates, direction marks, BOM, tags) but the zero-width joiner and
  non-joiner (emoji sequences, Persian and Indic scripts), its
  whitespace collapsed to single spaces, cut to `registry.ObjectLength` (80)
  characters followed by "…". Invalid arguments give none; a tool that
  declares no activity is unknown.
- `agent.Tools` has `Describe` (the session's `without` and a sub-agent's
  `scoped` tools forward it). `agent.ToolCallStarted` carries `Known` and
  `Object`, sent as `known` and `object` on the `ToolCallEvent`. On a
  reopened conversation, `Transcript` derives them again for each
  `ChatToolCall`, through the `wails.ToolActivities` the composition root
  gives the chat service (`WithToolActivities`, the registry): nothing is
  persisted.
- An assistant `ChatMessage` lists its texts and its calls in the order they
  happened as `parts` (`{kind: "text", text}` or `{kind: "tool", callId}`);
  `text` and `toolCalls` stay. A text of a later model call continues a text
  part after a blank line, as `text` does. The live thread builds the same
  parts from the stream (`Turn.parts`), and `AssistantTurn` renders them in
  order; an answer without parts (an older backend) reads as its calls, then
  its text.
- The line is composed in the frontend: `activity(call, t)` and
  `activityLine(call, t)` (`features/chat/model/activity.ts`, exported by the
  feature). A known call reads `tool.action.<name>.done` once it succeeded,
  `tool.action.<name>.running` otherwise; a refused, failed or stopped call
  adds its outcome (`tool.activity.refused`, `failed`, `stopped`); an unknown
  tool reads `tool.activity.unknown.running` or `done` with its name, never
  an object. The key is chosen from `known`, never from the keys that exist.
  The tool block, its label and the step indicator read these functions.
- The object comes from the model: the block renders it as a plain React
  text node, never as Markdown or a link, and the separator before it is
  drawn by the style. The expanded block shows the tool's name, its raw
  arguments and its result.
- `TestEveryBuiltinToolReadsAsAnAction` (`cmd/assistant`) fails when a
  built-in tool declares no activity, when one has no
  `tool.action.<name>.running` or `.done` in `en.json` or `fr.json`, or when
  a locale has the verbs of a tool Kleia does not have.
- A model that cannot use tools gets its request without them, and the
  agent emits the notice `agent.tools_unavailable` (`model`) instead of an
  event of its own.

## Repository layout

| Folder | Role |
| --- | --- |
| `cmd/assistant` | the desktop's composition root, the only place that assembles its pieces |
| `cmd/toolkit-gateway` | the Kleia toolkit gateway's composition root (ADR 0084) |
| `internal/gateway` | the toolkit gateway's core: identities, upstreams, rules |
| `proto`, `pkg/toolkitpb` | the toolkit gateway's protobuf contract and its generated Go code |
| `internal/domain` | agent loop, conversations, policy, summaries |
| `internal/command`, `internal/registry` | security core: Command and tool registry |
| `internal/ports` | port interfaces |
| `internal/adapters` | Wails, SQLite, keyring, YAML, MCP… |
| `internal/modules` | modules (tasks, notes, files, emails, CLI profiles…) and LLM providers |
| `frontend` | React interface |
| `docs` | this site: guide, design and ADRs |
