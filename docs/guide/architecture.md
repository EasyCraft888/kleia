# Architecture

Kleia est une application de bureau Wails v3 : un backend Go et une interface
React en TypeScript strict, servie dans le WebView natif du système.

Cette page donne la vue d'ensemble. Le détail est dans les
[spécifications fonctionnelles](../conception/specifications.md) et les
raisons de chaque choix dans les [ADR](../adr/README.md).

## Backend hexagonal

Le domaine (boucle de l'agent, conversations, politique de validation,
résumés) ne connaît que les ports. Les adaptateurs et les modules implémentent
ces ports ; seul `cmd/assistant` les assemble.

```mermaid
flowchart LR
  subgraph racine["cmd/assistant (composition)"]
  end

  subgraph coeur["Cœur"]
    domain["internal/domain<br/>agent · conversation · policy · summary<br/>attachment"]
    ports["internal/ports<br/>LLM · Approver · ConversationStore<br/>Journal · Secrets · Config · Notifier<br/>Questioner · Usage · WebSearch · Memory<br/>ToolRunHistory · NoteStore · AttachmentStore"]
    noyau["internal/command · internal/registry<br/>noyau de sécurité"]
  end

  subgraph impl["Implémentations"]
    adapters["internal/adapters<br/>wails · sqlite · keyring · yamlconfig<br/>wasmhost · nativehost · mcpclient<br/>notesfs · attachmentfs · imageconv<br/>docextract"]
    modules["internal/modules<br/>todo · notes · files · email · websearch · memory<br/>providers (anthropic, openai)"]
    plugins["internal/plugins<br/>catalog · installer · signing · lifecycle"]
  end

  domain --> ports
  noyau --> ports
  adapters -. implémentent .-> ports
  modules -. implémentent .-> ports
  racine --> domain
  racine --> adapters
  racine --> modules
  racine --> plugins
```

Ces frontières sont imposées par depguard dans `.golangci.yml` :

| Paquets | Ne peuvent pas importer |
| --- | --- |
| `internal/domain` | adaptateurs, modules, plugins, Wails |
| `internal/ports`, `internal/command`, `internal/registry`, `internal/fsguard`, `internal/appdirs` | adaptateurs, modules, plugins, Wails |

Un import interdit fait échouer `task lint`, donc la CI.

## Outils locaux, modèle distant

Le modèle n'exécute rien : il reçoit la liste des outils et répond par une
demande d'appel. Chaque demande traverse le noyau de sécurité avant d'être
exécutée localement.

```mermaid
sequenceDiagram
  participant U as Utilisateur
  participant A as Boucle de l'agent
  participant L as Port LLM
  participant P as Politique
  participant C as Command
  U->>A: message
  loop jusqu'à une réponse texte ou la limite de tours
    A->>L: historique + outils disponibles
    L-->>A: demande d'appel d'outil
    A->>P: automatique, à confirmer ou interdit ?
    P-->>A: décision (Approver si à confirmer)
    A->>C: exécution validée contre le schéma
    C-->>A: résultat (journalisé)
  end
  A-->>U: réponse
```

Voir [Boucle de l'agent](../conception/specifications.md#boucle-de-l-agent)
et l'[ADR 0005 – Modèle Command](../adr/0005-modele-command.md).

## Files module

`internal/modules/files` provides `files.search` (by name and/or content),
`files.read` (a text file, capped, binary refused), `files.create`,
`files.move` and `files.delete`. Every path goes through
`internal/fsguard`, built on each call from the allowed folders of the
current settings plus the protected zones of `appdirs.Dirs.Protected()`: a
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
under the user's rules, which win.

A downloaded file (macOS `com.apple.quarantine`, Windows `Zone.Identifier`,
Linux `user.xdg.origin.url`, or a file under the user's Downloads folder) is
external content: the tool sets `Output.External` and the `Command` marks the
result untrusted ([ADR 0012](../adr/0012-handler-raises-untrusted-mark.md)).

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
SHA-256 of the bytes ([ADR 0014](../adr/0014-attachments.md)). The SQLite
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
`model/attachments.ts`) warns on a chip, and blocks sending, when Kleia
cannot send its kind yet (`SENDABLE_KINDS`: images, texts, PDFs and office
documents) or when the selected model does not read it natively (`NATIVE_ONLY`,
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
extracted text (see "Office documents" below); any other kind (audio,
video) fails with `attachment.kind_not_supported` (`kind`, `name`); a
missing blob of the new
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

The extractor is `internal/adapters/docextract` (ADR 0014): anydoc compiled
to WASI (`tools/anydoc-wasm`, rebuilt by `task anydoc:build`), embedded
gzip-compressed with its SHA-256 (`anydoc.wasm.gz`, `anydoc.wasm.sha256`;
`docextract.Module` checks it), run by wazero's compiler. `docextract.New(
Options{CacheDir, MemoryBytes, Concurrency, Timeout, CacheBytes})`: the
module is compiled once (`Warm`, called in the background by
`cmd/assistant`; the compiled code is cached in `appdirs.Dirs.CompiledWasm`,
a protected zone), each document runs in a fresh instance with stdin and
stdout only (no file system, environment or network), under a memory cap
(512 MB), a timeout (1 min) and a bound of two at once, cancelled with its
context (`WithCloseOnContextDone`). The module writes a PDF's pages
separated by form feeds, an empty page for one without a reliable text
layer, and tells the outcome by its exit code (4 encrypted; any other
failure, a trap included, is `ports.ErrDocumentUnreadable`). The texts of
the last documents (16 MB) are kept in memory by the SHA-256 of their bytes:
a PDF is extracted when attached, then for each request that sends it to a
model that does not read PDFs. depguard keeps `github.com/tetratelabs/wazero`
out of the domain and the core.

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
notice `attachment.office_omitted` (`names`). A sheet over anydoc's limit
of two million XML nodes per part (about half a million cells) cannot be
read at all: `attachment.office_unreadable` when attached (ADR 0014).

The module writes the shapes ADR 0014 describes thanks to a patch of
anydoc (`tools/anydoc-wasm/patches/anydoc.patch`): every sheet under its
name, one `## Slide n[: <title>]` section per slide, speaker notes after a
`Notes:` line. `task anydoc:build` fetches the pinned commit into
`tools/anydoc-wasm/vendor/anydoc` (ignored by git and excluded from the
crate's workspace), applies the patch, then builds.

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

## MCP client

`internal/adapters/mcpclient` connects the MCP servers of the settings
(`mcp.servers`) with the official Go SDK
([ADR 0013](../adr/0013-mcp-client.md)): a local program over stdio (a
privileged plugin, ADR 0003) or a remote server over Streamable HTTP. The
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
  A list change replaces the server's tools (`UnregisterPrefix` then
  `Register`); a call in flight keeps its Command.
- Every MCP tool is `SideEffect` + `Untrusted`, with no default rule: it
  asks the user until a rule says otherwise, and its result taints the
  conversation. The handler's context carries the Command's time limit and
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

## Frontend par features

`frontend/src` est découpé en `app/` (shell et composition), `features/<nom>/`
et `shared/`. La règle ESLint `kleia/feature-boundaries`
(`frontend/eslint-rules`) fait échouer le lint sur :

- un import entre deux features ;
- un import profond dans une feature au lieu de son `index.ts` ;
- un import de `features` ou `app` depuis `shared` ;
- un accès aux bindings ou au runtime Wails hors d'un dossier `api/`.

## Error codes at the Wails boundary

The backend never sends human text to the interface. Every error that
crosses the Wails boundary is a stable code of the catalogue
`internal/errcode` with string parameters; the frontend maps it to the locale
key `errors.<code>` (`frontend/src/shared/errors`).

- A bound method returns its errors through `fail(err)`, and
  `Options.MarshalError` sends `{ "code": …, "params": { … } }` as the cause
  of the rejected call: the message itself is the code, never the Go text.
- Events carry the same payload (`AgentEvent.error`).
- `wails.Classify` gives known domain errors their code; any other error
  becomes `internal` and is logged on the Go side.
- The catalogue is exported to TypeScript as the `Code` enum of the
  generated bindings. `TestCatalogueIsTranslated` fails when a code has no
  `en` or `fr` translation; an unknown code shows a generic message with the
  code and is logged.

| Error reaching the interface | Code | Parameters |
| --- | --- | --- |
| user cancellation (`context.Canceled`) | `cancelled` | |
| agent turn limit (`agent.TurnLimitError`) | `agent.turn_limit` | `max` |
| model provider failure (`agent.ErrModel`) | `model.failed` | |
| unknown conversation (`ports.ErrConversationNotFound`) | `conversation.not_found` | `id` |
| unknown memory (`ports.ErrMemoryNotFound`) | `memory.not_found` | `id` |
| unsupported interface language | `settings.unsupported_language` | `language` |
| settings rejected on save (`yamlconfig.InvalidError`) | `settings.invalid` | |
| malformed month (costs screen) | `costs.invalid_month` | `month` |
| file preview refused: no allowed folder, outside them, protected zone (`fsguard`) | `files.no_folder`, `files.outside_folders`, `files.protected_zone` | |
| file preview: missing file, not a text file | `files.not_found`, `files.not_text` | |
| tasks view: unknown id (`todo.ErrUnknown`) | `tasks.not_found` | `id` |
| tasks view: invalid task or status (`command.ErrInvalidArgs`) | `tasks.invalid` | |
| notes view: unknown id (`ports.ErrNoteNotFound`) | `notes.not_found` | `id` |
| notes view: invalid title, update, query or base (`ports.ErrNoteInvalid`) | `notes.invalid` | |
| notes view: the note changed since the editor loaded it (`ports.ErrNoteConflict`) | `notes.conflict` | `id` |
| MCP server down (status of the settings) | `mcp.start_failed`, `mcp.handshake_failed`, `mcp.crashed` | `id` |
| MCP tool skipped (status of the settings) | `mcp.invalid_schema`, `mcp.name_collision`, `mcp.invalid_tool_name` | `tool` |
| MCP servers section: invalid field, duplicate or unknown id, secret without value | `mcp.invalid_server`, `mcp.duplicate_server`, `mcp.unknown_server`, `mcp.missing_secret` | `field`, `id`, `name` |
| anything else | `internal` | |

A new code is added to `internal/errcode`, to `Catalogue()` and to both
locale files.

Notifications follow the same rule: `ports.Notification` carries a code
(`ports.NotificationCodes()`) and parameters, translated by the frontend
under `notifications.code.<code>`. The native notification is written by the
frontend in the user's language and handed to `NotificationCenter.ShowNative`.

## Generated forms

Module and plugin settings, and the arguments of a tool without a dedicated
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
  `module/<id>/<field>` and never written to `config.yaml`.
- Built-in module labels are locale keys `modules.<id>.fields.<field>`;
  plugin labels are shown as their manifest gives them.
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

## Organisation du dépôt

| Dossier | Rôle |
| --- | --- |
| `cmd/assistant` | racine de composition, seul endroit qui assemble les pièces |
| `internal/domain` | boucle de l'agent, conversations, politique, résumés |
| `internal/command`, `internal/registry` | noyau de sécurité : Command et registre des outils |
| `internal/ports` | interfaces des ports |
| `internal/adapters` | Wails, SQLite, keyring, YAML, Wasm, MCP… |
| `internal/modules` | modules (tâches, notes, fichiers, emails…) et fournisseurs LLM |
| `internal/plugins` | catalogue, installation, signature, cycle de vie |
| `pkg/sdk`, `sdk-ts` | SDK publics des auteurs de plugins |
| `frontend` | interface React |
| `docs` | ce site : guide, conception et ADR |
