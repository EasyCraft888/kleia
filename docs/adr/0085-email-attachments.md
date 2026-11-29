# 0085 – Email attachments

- Status: accepted
- Date: 2026-11-29
- Amends: [0021](0021-tool-preparation.md) in part (`Prepare` stats and
  hashes the files of `email.send`, bounded by the call's context),
  [0079](0079-permission-constraints-and-requests.md) in part (the
  `folders` constraint bounds the attachments of `email.send`),
  [0029](0029-mail-app-automation.md) in part (a send script is given the
  paths of files to attach: copies Kleia staged, never the user's files)
- Cites: [0005](0005-command-model.md), [0023](0023-edited-arguments-reported-to-the-model.md), [0024](0024-sent-copy.md),
  [0026](0026-reply-threading.md), [0030](0030-attachments.md), [0048](0048-configurable-contamination.md),
  [0054](0054-bash-tool-sandbox.md), [0082](0082-projects.md)

## Context

`email.send` sends plain text only. The user asks Kleia to "send Bob the
Q3 report": the report is a file of the folders the files tools may read.
Sending it means a file of the user's disk leaving the computer, which is
exactly what the security core is there to watch: the model must never be
able to send what the user did not see, nor a file the files tools could
not read, nor a file that changed between the approval and the send.

The adapters do not all send the same way: SMTP and Gmail submit the
message `email/compose` renders; Outlook (Microsoft Graph) submits it too,
but under a request size cap of its own; the mail apps (Apple Mail, classic
Outlook) build the message themselves from a script.

## Decision

### Paths, never content

`email.send` takes `attachments`: an array of paths (`maxItems` 10, the
default number of attachments of a message of [ADR 0030](0030-attachments.md)).
The model gives paths only, never the bytes of a file: Kleia reads them.
The schema tells the model the files are read from the user's allowed
folders and that the user approves them.

### The files tools' guard

Each path is checked by `fsguard` for reading through the files tools'
own guard: `email.Deps.Guard` is `files.Deps.Guard` (exported for it),
wired in `cmd/assistant`. The attachments follow the same allowed folders,
narrowed to a project's ([ADR 0082](0082-projects.md)), and the same
protected zones as `files.read`; one source of roots. A nil guard refuses
every call with attachments (fail closed).

A refused path reuses the files tools' codes, naming the path as the model
wrote it: `files.no_folder`, `files.outside_folders {path}`,
`files.protected_zone {path}`, `files.not_found {path}` (a missing file, a
folder, a special file).

### Prepared before the approval (amends 0021)

`Prepare` checks, in this order, every path through the guard, that it is
a regular file, the limits, then hashes each file (SHA-256), reading at
most the size its stat gave: a file that changed in between is refused
(`email.attachment_changed`). A file over the limit is never read.
Hashing is the one read of `Prepare` that is not "settings and secrets
only": it is local, read only, and bounded by the
call's context.

The result goes into a reserved argument, **`attachmentFiles`**:
`[{path, size, sha256}]`, `path` resolved. It is in `Spec.Fixed` (the user
edits the draft, not the files approved, [ADR 0023](0023-edited-arguments-reported-to-the-model.md)),
and a call where the model sets it is refused
(`ErrAttachmentFilesReserved`, as `thread` is, [ADR 0026](0026-reply-threading.md)).
**Alignment contract**: `attachmentFiles[i]` is the file of
`attachments[i]`, one entry per path in the same order, a path given twice
included (two entries); `Prepare` never reorders nor deduplicates. The
approval view relies on it: it pairs the two lists by index, shows
`attachmentFiles` (the paths as resolved, never the names alone) and edits
`attachments` only. Lists of other lengths, or a malformed entry, are shown
read-only. `Prepare` also sets the approval detail `attachmentsLimit` (see
Limits).

An entry also carries **`downloaded: true`** when the file came from the
Internet, as the files tools' download detection tells it:
`email.Deps.Downloaded` is `files.Deps.Downloaded`, wired in
`cmd/assistant` as the guard is (a Downloads folder, the macOS quarantine
marker, the Windows `Zone.Identifier` stream, the xdg origin attribute on
Linux), asked about the resolved path. A nil detector marks no file. The
mark is information for the approval view only: `Run` ignores it, and, in
`attachmentFiles`, it is fixed like the rest of the entry. A file not
downloaded carries no such key (`omitempty`).

### The approval view

The email view (`features/validation`, E46-3) lists the attachments under
the body: per file a checkbox (checked = sent), its name, its size in
binary units, its full path. Unchecking a file drops its index from
`attachments`, an edited argument the model is told about
([ADR 0023](0023-edited-arguments-reported-to-the-model.md));
`attachmentFiles` is sent back as prepared, so `Run` ignores the entry of
a removed path. Every file may be removed (`attachments: []`). The view
never adds a file nor changes a path: a file the model did not name is
never read. It totals the files kept, in their own bytes, and warns when
their encoded size is over 80 % of `attachmentsLimit`, which it writes as
`floor(limit × 3/4)` in binary units (the files that fit); without the
detail, no warning.

### Limits

One constant, **20 MiB** (20 971 520 bytes) of encoded (base64) size, for
all the attachments of an email together; a single file may use all of
it. Over it, the call is refused before the approval:
`email.attachment_too_large {name, size, limit}` for one file,
`email.attachments_too_large {size, limit}` for the total, sizes in
decimal bytes. No setting.

For an email with attachments, `Prepare` sets the approval detail
**`attachmentsLimit`** (`email.DetailAttachmentsLimit`): the limit of the
account on the attachments' encoded size, all together, in decimal bytes,
from `attachmentsLimit(kind)` in `accountlimit.go`, the one source the
check agrees with. It is `MaxAttachmentsSize` (20 971 520) for every kind
but Outlook; for Outlook, see below.

### Read at run time

`Run`, after the approval, resolves each path of `attachments` again,
requires its entry in `attachmentFiles`, checks the limits again from the
entries, reads each file once and compares its size and SHA-256 with the
entry; the bytes sent are those bytes. A file missing, changed (another
size, other bytes), resolved elsewhere or without an entry refuses the
send with `email.attachment_changed {name}`: nothing leaves. An entry
whose path the user removed from `attachments` is ignored.

### The message

`Draft.Attachments` are `{Name, ContentType, Content}`. The media type is
found from the content (`attachment.Detect`); the name's extension is only
a fallback when the content says no more than `application/octet-stream`.

Without attachments, `compose.Render` writes the same single `text/plain`
message as before, byte for byte. With them, a `multipart/mixed` message:
the text part as before, then each file in base64 with
`Content-Disposition: attachment` and its file name (RFC 2231 `filename*`
when not ASCII, in RFC 2231 continuations when long, so a header line
never splits it), under one random boundary per message, so the copy of
[ADR 0024](0024-sent-copy.md) is still the message sent plus its Bcc
header, byte for byte.

### Adapters

Every kind of account sends attachments; none sends an email without the
attachments the user approved.

SMTP and Gmail send the message `email/compose` renders. Gmail's JSON
`messages/send` body is capped well under the limit, so every Gmail send
goes through the API's **multipart upload endpoint**
(`POST /upload/gmail/v1/users/me/messages/send?uploadType=multipart`: the
JSON metadata `{threadId?}`, then the message as `message/rfc822`). A
failure once the request is written leaves the outcome unknown, never
retried, as before.

### Outlook: one sendMail, under Graph's direct-send limit

The Outlook adapter keeps its single path: the message `email/compose`
renders, attachments included, given once to `sendMail` as MIME in base64.
That request carries a message only up to Graph's direct-send limit, so
Kleia caps its body at **`email.MaxSendMailRequest` = 3 MiB** (3 145 728
bytes). The MIME is base64 twice (the files in the MIME, then the MIME in
the request) with line breaks: a file of about **1.6 MiB** is the largest
an Outlook account sends.

- **Before the approval**, `Prepare` refuses a call whose estimated request
  is over the limit of its account's kind, `requestLimit(kind)` (3 MiB
  for Outlook, none for the other kinds). The estimate is deterministic, from the files' sizes
  only: a margin of 64 KiB for the headers and the text, 1 KiB per
  attachment for its part's headers, each file in base64 in lines of 76
  characters, the whole in base64 again. It is never under the real
  request when the text fits its margin.
- **The limit the approval tells** is that estimate inverted, for one
  file (`maxEncodedPart`): the request is the MIME in base64, so the MIME
  is at most `3 × floor(3 MiB / 4)` = 2 359 296 bytes; less the margins
  (64 KiB + 1 KiB), the part has 2 292 736 bytes for the encoded file `e`
  and its line breaks, `e + 2 × ceil(e / 76)`. The largest multiple of 4
  that fits is **2 233 944** encoded bytes, a file of 1 675 458 bytes
  (about 1.6 MiB). A file encoding to it passes the check, one byte more
  of file is refused (a unit test pins both). Several files take one part
  margin each and are refused a little sooner: the view's warning at 80 %
  leaves that room.
- **In the adapter**, the request actually rendered is checked again
  before anything is written: over the limit (a text longer than the
  margin), the send is refused and nothing leaves.

Either refusal is `email.attachments_too_large_for_account {account,
size, limit}` (invalid arguments), `size` the estimated or real request
in bytes. Kleia never makes an Outlook draft, never opens an upload
session, and asks for no `Mail.ReadWrite`: larger files on Outlook are a
later, opt-in decision. The outcome stays honest: a failure once the
request is written is still `ErrOutcomeUnknown`, never retried.

### Mail apps: a private staged copy (amends 0029)

Apple Mail and classic Outlook attach a file from a path. Giving them the
user's own file would reopen what the hash closed: the file could change
between `Run`'s check and the app's read. So the sender of a mail app
(`mailapp.NewSender(…, mailapp.WithStaging(dirs.Outgoing))`, wired in
`cmd/assistant`) stages the bytes `Run` verified:

- `appdirs.Dirs.Outgoing` (`<Data>/outgoing`) is a protected zone of its
  own: the files tools can neither read nor write it.
- Per send, a folder `os.MkdirTemp(Outgoing, "send-")` (0700); each file
  written `O_CREATE|O_EXCL`, 0600, under its own name. A name that is not
  a file name (empty, `.`, `..`, a separator) or two names the file system
  does not tell apart refuse the email (`ErrInvalidDraft`), nothing staged.
  So that the user never approves an email refused afterwards, `Prepare`
  already refuses, for these kinds, two attachments whose file names are
  equal without case: `email.attachment_name_taken {name}` (invalid
  arguments).
  Without a staging folder, an email with attachments is refused (fail
  closed).
- The send script is given `attachments`: the absolute paths of the
  copies, each checked by Go to be directly inside this send's folder. The
  scripts check each again (an absolute path of an existing regular file)
  and attach it before sending, inside the block that discards the
  message on failure (`invalid_argument`): JXA adds
  `Mail.Attachment({fileName: Path(p)})` to the message's content,
  PowerShell calls `MailItem.Attachments.Add(p)`.
- Classic Outlook copies the file into the message while the script runs:
  the send folder is deleted as soon as the script returns. Apple Mail may
  read the files later, while the message is queued: its send folder is
  deleted at once only when the script failed before sending (refused,
  invalid, the app or the account unavailable); otherwise the send folders
  older than **one hour** are swept, before each send with attachments and
  at the start of the application.

The scripts are still given data only, never script text (ADR 0029): the
paths are Kleia's own, in a folder the model cannot name.

### Result and journal

The result of a sent email lists the attachments sent, from the draft
`Run` sent (after the user's removals): `attachments: [{name, size}]`,
the file name and its size in bytes, absent without attachments. The
journal entry keeps the same array as a fact, `attachments`, in compact
JSON (`Output.Journal`, [ADR 0054](0054-bash-tool-sandbox.md)). Neither
ever holds a path nor a byte of content: the journal's digest of the
arguments stays the only trace of the paths.

### Timeout

`email.send` gets its own `Spec.Timeout`, **5 minutes**, for the run
after the approval (the wait for the user is not counted): the core's
60 s default would turn a 20 MiB upload on a slow uplink into an unknown
outcome. The Gmail adapter's HTTP client no longer has a timeout of its
own: each request is bounded by its context, or by its former 60 s when
the context has none.

### Permissions (amends 0079)

`email.send` declares the `folders` kind of constraint: its targets add
the path of each attachment, resolved by the guard (as written when it
cannot be), so a rule bounded by folders bounds what an email may attach.

### Contaminated conversations

Attaching a local file is the textbook exfiltration path of a prompt
injection ("send ~/Documents/… to x@y"). No new mechanism in the core
guards it: the rules already in place do.

- **`email.send` is once-only** ([ADR 0005](0005-command-model.md),
  [ADR 0079](0079-permission-constraints-and-requests.md)): every email,
  attachments included, is approved on its own, in a clean conversation
  as in a contaminated one. Its dialog offers "yes, this time" only; no
  grant of any kind covers it, neither for the session nor "even in
  contaminated conversations", saved from a dialog or in the user's
  defaults; a `permissions.request` asking `auto` for it is answered
  `once_only`.
- **A user rule at `auto`** for `email.send` stays the user's decision:
  Kleia does not override it. It still asks in a contaminated
  conversation, as every side effect does
  ([ADR 0048](0048-configurable-contamination.md)), and a `folders`
  constraint on it bounds what an email may attach (Permissions).
- **The warning.** When the approval is contaminated
  (`approval.contaminated`, already on the request) and the draft has
  attachments, the attachments block of the email view warns "This
  conversation contains external content: check that you meant to send
  these files", in addition to the dialog's usual contamination warning.
  A clean conversation, or a draft without attachments, shows none.
- **The downloaded flag.** A file marked `downloaded` in
  `attachmentFiles` (Prepared before the approval) is flagged in its row,
  "Downloaded", contaminated or not.

## Consequences

- A file leaves only from the folders the files tools may read, as the
  user approved it, and only if it did not change since.
- The approval view lists every attachment by its full path and size, and
  lets the user remove one, never add one: what leaves is what the window
  showed, minus what the user unchecked.
- In a contaminated conversation, the approval of an email with
  attachments warns about the files, and a downloaded file is flagged in
  its row; each such email is still approved on its own.
- The result and the journal say which files were sent, by name and size.
- The limit is checked on base64 without line breaks: the message on the
  wire is about 3 % larger.
- `Prepare` may now read up to 20 MiB of local files before an approval.
- An Outlook account sends about 1.6 MiB of files at most; the other
  kinds, 20 MiB encoded.
- Apple Mail may refuse a message after it queued it (a server limit, a
  network failure): Kleia was told it was sent, and does not see it.
- A copy of an attached file stays up to an hour in the protected outgoing
  folder after an Apple Mail send.
- The real JXA and PowerShell scripts are checked by hand (ADR 0029): CI
  runs the fake bridge, which reads the staged files as the app does.

## Alternatives rejected

- **Content in the arguments**: the model could send bytes the user never
  saw, from anywhere it read them; and the arguments would carry megabytes.
- **A guard of its own for email**: two sources of allowed folders that
  could drift; the files tools' guard is the one the user configures.
- **Reading the files in `Prepare` and carrying their bytes to `Run`**:
  the arguments would hold the content; the hash gives the same guarantee.
- **Sending the attachments the adapter supports and dropping the
  others**: an email sent without what the user approved.
- **An Outlook draft and an upload session for large files**: they need
  `Mail.ReadWrite`, a permission to change the whole mailbox, for a
  feature most emails do not need; left to a later opt-in.
- **Giving a mail app the user's own file**: it could change between the
  check and the app's read; the staged copy is the bytes approved.
- **Passing the files' content to the script**: the payload of a script
  is bounded (`MaxPayload`), and the app attaches from a path anyway.
