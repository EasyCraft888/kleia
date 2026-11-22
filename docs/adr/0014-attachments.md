# 0014 – Attachments: a content-addressed copy, with the user's provenance

- Status: accepted
- Date: 2026-11-22

## Context

Epic E17 lets the user attach files to a message: images, text and code,
PDF, office documents, and later audio and video. Until now a message could
only carry an image inline (`ports.ImagePart`, the bytes in the message, so
in the database row). Attachments raise four questions:

- **Storage.** Keep a reference to the original file (its path), or copy its
  bytes into Kleia? A reference is free, but the file can move, change or
  disappear, and reading it later goes through the allowed folders of the
  files module, which may no longer include it. A copy costs disk space, but
  the conversation shows and replays what the user actually sent.
- **Trust.** The core marks external content (a web page, an email, a
  downloaded file read by a tool) untrusted, and an untrusted result taints
  the conversation ([ADR 0005](0005-modele-command.md),
  [ADR 0012](0012-handler-raises-untrusted-mark.md)). Is an attachment
  external content?
- **Size.** A document can be far larger than a model's context.
- **Type.** A file name says nothing reliable about the content.

## Decision

**A content-addressed copy.** The bytes of an attachment are copied into
`appdirs.Dirs.Attachments` (`attachments/` under the data folder), one file
per blob, named after the hex SHA-256 of the bytes. The same bytes attached
twice, in one conversation or in several, are one blob. The original path is
never kept. The folder is listed in `appdirs.Dirs.Protected()`: the files
module never reads nor writes it, whatever folders the user allows. A blob is
written to a temporary file then renamed: it is whole or absent.

The message keeps a `ports.AttachmentPart`, metadata only: the id (the
hash), the original file name (for display), the media type, the size and a
kind (`image`, `text`, `pdf`, `office`, `audio`, `video`). The SQLite codec
stores it as such; a message saved earlier with an inline `ImagePart` still
loads. The store is a port, `ports.AttachmentStore` (`Put`, `Get`, `Delete`, `List`),
byte-level: it knows nothing of messages.

Deleting a conversation deletes the blobs no remaining message references:
`ConversationStore.Delete` returns them in the same transaction as the
deletion. This holds for an incognito conversation too: its blobs are stored
like any other and go with it.

**The media type comes from the content.** It is detected from the bytes
(magic numbers; the entry naming the type of an OOXML or ODF archive; valid
UTF-8 or UTF-16 text), never from the file extension, in a small pure-Go
detector in `internal/domain/attachment`, without a new dependency
(`net/http.DetectContentType` misses office documents and most audio). A
content of no known kind is refused (`attachment.unsupported_type`). The kind
derives from the detected type.

**An attachment has the user's provenance.** The user picked the file and
sent it; it is part of their message. It never taints the conversation: no
external-content banner, and automatic tools stay automatic. The rule that
sensitive content goes only to local models does not apply to attachments
either: the user chose both the file and the model. A downloaded file the
user attaches is still the user's choice; the same file read by a tool stays
external content, as before.

**Limits are settings, and a document over the limit is the user's call.**
The size per file, the number of files per message and the total size per
message are settings (`attachments` in `config.yaml`; defaults 32 MB, 10 and
64 MB). Going over one is an error code with its parameters
(`attachment.too_large`, `attachment.too_many`,
`attachment.message_too_large`), checked for all the files added at once
before any byte is stored. The per-file byte limit (`attachment.too_large`)
is a hard refusal, because Kleia cannot store the file. For a document (text, PDF, office) whose
extracted text is over what can be sent, the backend reports it over the
limit, with the limit and the truncated size; the interface shows the
attachment in that state and blocks sending until the user picks "Send
truncated" or "Remove". Sent truncated, the model sees an explicit
truncation marker and the message says so. Nothing is ever cut or dropped
silently.

**Never dropped silently.** Before each model call, the agent resolves every
`AttachmentPart` of the request, in the order the user attached them, by
reading its blob: a provider adapter never receives one. A kind Kleia cannot
give a model yet fails with `attachment.kind_not_supported`, and a blob no
longer stored with `attachment.not_found`, before the message is added. An
earlier attachment whose blob is gone is not dropped either: the model reads
a placeholder naming it (`[attachment: <name> — no longer available]`) and
the user is told once per message (`attachment.missing_omitted`).

**Images are prepared for the model, never sent as stored.** Before each
request an image is decoded, downscaled to the provider's long side and
byte limits (on `ports.Capabilities`, filled by each adapter) with its
aspect ratio kept, its EXIF orientation applied, and re-encoded: the bytes
sent carry no metadata (location, device), and the stored original is
unchanged. The model reads the file name before each image. A new message
whose images alone break the model's limits per request (count, or bytes
once prepared) is refused with a code; otherwise the oldest earlier images
over them are left out of the request, each replaced by a placeholder
naming it, and the user is told once: a conversation is never stuck by its
history, and the stored conversation keeps every image. The processing is pure Go in the domain (stdlib decoders and
`golang.org/x/image` for WebP and scaling, no cgo), with an EXIF orientation
parser of our own rather than a dependency. An image of more than 40 MP is
refused from its header when it is attached. A HEIC/HEIF photo, which no
pure-Go decoder reads reliably, is converted to JPEG when it is attached,
where the platform has a converter (`sips` on macOS, behind
`ports.ImageConverter`), and stored as that JPEG so every view and model
reads it; elsewhere it is refused, and a conversion that fails has its own
code.

**A blob is held from its registration to the save of its message.** One
lock in the domain (`attachment.Keeper`) covers registering a blob until the
message that references it is saved, and deleting a conversation until its
orphan blobs are removed: a deletion never removes a held blob. An
attachment registered and never sent is deleted when the application quits,
and a sweep at startup deletes the blobs no message references, once older
than a grace period (one hour), which also covers a crash between the store
and the save.

## Consequences

- The disk use grows with the attachments; the same file attached again costs
  nothing. Blobs of deleted conversations go with them.
- Moving or editing the original file has no effect on a conversation.
- Between its registration and the save of its message, a blob is
  referenced by no message, only held in memory by the `Keeper`: a crash in
  that window leaves an unreferenced blob, which the startup sweep removes.
- Detection is limited to the formats listed in the detector; a new format is
  a new signature and a test.
- Planned reuse points: a `TextExtractor` port turns a PDF or an office
  document into text for the models that cannot read it, and a
  `Transcriber` port turns audio (and the sound of a video) into text. The
  `audio` and `video` kinds exist from the start so that these can come
  later without a change of the model or of the stored data.
