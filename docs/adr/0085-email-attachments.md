# 0085 – Email attachments

- Status: accepted
- Date: 2026-11-29
- Amends: [0021](0021-tool-preparation.md) in part (`Prepare` stats and
  hashes the files of `email.send`, bounded by the call's context),
  [0079](0079-permission-constraints-and-requests.md) in part (the
  `folders` constraint bounds the attachments of `email.send`)
- Cites: [0023](0023-edited-arguments-reported-to-the-model.md), [0024](0024-sent-copy.md),
  [0026](0026-reply-threading.md), [0030](0030-attachments.md),
  [0082](0082-projects.md)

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
The approval view reads `attachmentFiles`; there is no approval detail for
it.

### Limits

One constant, **20 MiB** (20 971 520 bytes) of encoded (base64) size, for
all the attachments of an email together; a single file may use all of
it. Over it, the call is refused before the approval:
`email.attachment_too_large {name, size, limit}` for one file,
`email.attachments_too_large {size, limit}` for the total, sizes in
decimal bytes. No setting.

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

SMTP and Gmail send attachments. Gmail's JSON `messages/send` body is
capped well under the limit, so every Gmail send goes through the API's
**multipart upload endpoint**
(`POST /upload/gmail/v1/users/me/messages/send?uploadType=multipart`: the
JSON metadata `{threadId?}`, then the message as `message/rfc822`). A
failure once the request is written leaves the outcome unknown, never
retried, as before.

Outlook and the mail apps do not send attachments yet (E46-2):
`email.AttachmentsSupported(kind)` (IMAP/SMTP and Gmail) refuses a call
with attachments in `Prepare`, before any approval, and again in `Run`,
before the sender is opened, with `email.attachments_unsupported
{account}`; their adapters also refuse a draft with attachments. An email
is never sent without the attachments the user approved.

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

## Consequences

- A file leaves only from the folders the files tools may read, as the
  user approved it, and only if it did not change since.
- The approval view (E46-3) lists `attachmentFiles` and edits
  `attachments` only; until it does, an email's attachments are not shown
  in the approval window: E46-3 lands with this ticket's epic.
- The limit is checked on base64 without line breaks: the message on the
  wire is about 3 % larger.
- `Prepare` may now read up to 20 MiB of local files before an approval.

## Alternatives rejected

- **Content in the arguments**: the model could send bytes the user never
  saw, from anywhere it read them; and the arguments would carry megabytes.
- **A guard of its own for email**: two sources of allowed folders that
  could drift; the files tools' guard is the one the user configures.
- **Reading the files in `Prepare` and carrying their bytes to `Run`**:
  the arguments would hold the content; the hash gives the same guarantee.
- **Sending the attachments the adapter supports and dropping the
  others**: an email sent without what the user approved.
