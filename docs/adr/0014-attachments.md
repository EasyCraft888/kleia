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
kind (`image`, `text`, `pdf`, `office`, `audio`, `video`), and what Kleia
measured of the content: the page count of a document, the line count of a
text, the duration of a recording, and, to estimate its tokens (E17-15), the
pixel size of an image (`width`, `height`, as displayed), the length of the
text a model reads of a document (`textBytes`) and the length of a summary
(`derived.bytes`). The SQLite codec
stores it as such; a message saved earlier with an inline `ImagePart` still
loads. The store is a port, `ports.AttachmentStore` (`Put`, `Get`, `Delete`, `List`),
byte-level: it knows nothing of messages.

Deleting a conversation deletes the blobs no remaining message references:
`ConversationStore.Delete` returns them in the same transaction as the
deletion. This holds for an incognito conversation too: its blobs are stored
like any other and go with it.

**The media type comes from the content.** It is detected from the bytes
(magic numbers; the entry naming the type of an OOXML or ODF archive; text
in UTF-8, UTF-16 with its byte order mark, or Windows-1252 when it is not
valid UTF-8), never from the file extension, in a small pure-Go detector in
`internal/domain/attachment` (`net/http.DetectContentType` misses office
documents and most audio; Windows-1252 is decoded by
`golang.org/x/text/encoding/charmap`, already a dependency). A recognised
format Kleia does not take is refused (`attachment.unsupported_type`);
content that is no known format and not text once decoded (a NUL
character, or one control character in twenty, the CSI escape sequences of
a coloured log not counted) is binary, refused when it
is attached (`attachment.binary`). The kind derives from the detected type.
Every text (code, Markdown, CSV, JSON, YAML, XML, HTML, logs) is
`text/plain` with its charset: HTML is source, never handed to anything that
renders it.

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
is a hard refusal, because Kleia cannot store the file.

The text a document gives the model has a budget of its own: the setting
`attachments.max_text_kb` (200 KB of decoded text by default), capped to
half the model's context window when it is known (at four characters a
token), the rest being headroom for the conversation and the answer. A
document over it is reported over the limit, with the budget, its lines and
the lines that fit: when it is attached (against the setting), and at send
(`attachment.over_budget`, against the model's window), before anything is
saved. Sending waits for the user's choice on its chip, among three:

- **Send truncated.** The model reads the head of the text cut at a line
  boundary, followed by a marker it cannot miss
  (`[… truncated: showing 2,000 of 48,213 lines]`); the message records the
  lines sent, and its card says "Truncated to 2,000 lines". The head is cut
  from the original again on each request: nothing derivable is stored.
- **Summarize.** A compaction by chunked map-reduce summaries
  (`summary.SummarizeDocument`): each chunk, cut at line boundaries to fit
  the summarizing model, is summarized, then the summaries are combined in
  batches that fit one call, level after level, until one is left. The
  local model summarizes when one is configured (a provider marked local,
  or on a loopback address), otherwise the selected model; when the local
  model fails, the user may retry with the selected model, at its own
  estimate: the model is never switched silently. Before it runs, the chip
  shows the model and its provider, the estimated input tokens (chars/4)
  and, for a remote model, the estimated cost from the price grid (or that
  it is unknown); the user confirms. Its progress shows on the chip, and the user can cancel it. The
  calls go through the LLM port, never as a tool call, and need no
  confirmation beyond the user's click; their usage and cost are recorded
  like any model call. The summary is stored as a **derived blob** in the
  attachment store, referenced from the attachment
  (`AttachmentPart.Derived`: mode, blob id, chunks): reopening a
  conversation never summarizes again, the same bytes are summarized once
  however many times they are attached, and the model reads it as
  `<file name="…" summarized="true">` after a line saying it is a summary
  of N chunks. The card says "Summarized". The same bytes attached again
  after a message sent their summary reuse it
  (`ConversationStore.SavedSummary`) while its blob is stored, and two
  summaries made at once of the same bytes keep the first. A summary still
  running when its attachment is removed, the conversation left or the
  application quit is cancelled (`Keeper.OnForget`); the usage of the calls
  made is recorded all the same.
- **Remove.** The attachment is freed.

The choice travels with the message to send (`AttachmentRef.Overflow`), and
the `Keeper` stays the only owner of the registrations: it holds a summary
with the bytes it was made of, and `Claim` refuses a summary choice with
none (`attachment.summary_missing`). An earlier message whose text no
longer fits (the budget or the model changed) is sent truncated, with the
marker. Nothing is ever cut or dropped silently.

**A text is the user's content, between delimiters.** The model reads a
text attachment as `<file name="report.csv">…</file>`, the name escaped in
its attribute. It is user content, never wrapped as external content; a
`</file` inside the text is neutralised (`<\/file`) so a file cannot close
its own delimiter and pass what follows as coming from outside the file.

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

**A PDF is a document for a model that reads PDFs, its text for any
other.** A model whose capabilities say it reads PDFs (`Capabilities.PDF`:
Anthropic; an OpenAI-compatible model that declares a `file` input, as
OpenRouter reports it, or `native_attachments: [pdf]`) receives the PDF
itself after its file name (`[pdf: report.pdf]`): a `document` block with
its base64 source and its name as title for Anthropic, a `file` part holding
a `data:application/pdf` URL for an OpenAI-compatible provider
(`ports.DocumentPart`, in the request only). The PDFs of one request read
natively fit together in the model's PDF limits (`MaxPDFPages`,
`MaxPDFBytes`; Anthropic: 100 pages, 20 MB before encoding, under the
32 MB of a request), from the newest: the older ones over them are read as
text, and the user is told once (`attachment.pdf_as_text`). A model that
does not read PDFs reads the text, extracted locally through
`ports.TextExtractor`, page by page, each page after a marker
(`[page 2 of 12]`, `[page 3 of 12 — no selectable text]` for a page with no
text layer), through the pipeline of text files: between `<file>`
delimiters, under the text budget, with the user's choice over it. A choice
made over the budget is dropped for a PDF read natively, which is sent
whole.

The PDF is opened when it is attached, outside the `Keeper`'s lock: its page
count is stored with it (`AttachmentPart.Pages`, shown on its chip and its
card), one protected by a user password is refused
(`attachment.encrypted`; an owner password alone does not stop the
extraction, and Anthropic refuses an encrypted PDF too), and one of more
pages than the setting `attachments.max_pdf_pages` (500 by default) is
refused (`attachment.too_many_pages`); its size is the per-file limit of
every attachment. A PDF the extractor cannot read is kept, its page count
unknown: a model that reads PDFs may still read it, and sending it to any
other fails with `attachment.document_unreadable`. A PDF with no selectable
text at all (a scan) says so on its chip when the selected model does not
read PDFs, and sending it to such a model fails with
`attachment.no_text_layer`, "This PDF contains no selectable text" (OCR is
E13-5, through the same port); an earlier one reaches such a model as a
placeholder naming it, and the user is told once
(`attachment.documents_omitted`). The extracted text is not stored: it is
derived from the blob, extracted again for each request (the adapter keeps
the texts of the last documents in memory, by the SHA-256 of their bytes).

**The extractor is anydoc, compiled to WASI and run in-process under
wazero.** [anydoc](https://github.com/firecrawl/anydoc) (Firecrawl, MIT,
Rust; pinned to the commit of its v0.2.5 tag) converts PDF, DOCX, XLSX,
PPTX, ODF, RTF, EPUB and the legacy Office formats to Markdown. A small
wrapper crate, `tools/anydoc-wasm` (its `Cargo.lock` and
`rust-toolchain.toml` pin every dependency and the compiler), reads the
document on stdin and writes its text on stdout: a PDF page by page,
through anydoc's own PDF engine (`pdf-inspector`, called per page because
anydoc's whole-document output has no page markers, and fails a document
with a single scanned page), a page without a reliable text layer written
empty; any other format as one Markdown text; the outcome as a typed exit
code (encrypted, malformed, unsupported, resource limit). The module is
committed built, gzip-compressed (2.9 MB; 6.9 MB once decompressed), with
its SHA-256, and embedded (`go:embed`) in
`internal/adapters/docextract`; `task anydoc:build` rebuilds it, the paths
of the build machine remapped (`--remap-path-prefix`: no user name or local
folder in the module; it needs
Rust, CI does not: a test checks the embedded module against its checksum,
and the adapter refuses to compile a module that does not match). The
adapter runs it with wazero's compiler (pure Go, no cgo): no file system, no
environment, no network, only stdin and stdout; a fresh instance per
document; at most 512 MB of memory and one minute per document; two
extractions at once; cancellation through the context. Compiling the module
to machine code takes seconds once; wazero keeps the result in
`appdirs.Dirs.CompiledWasm` (`data/cache/wasm`), a protected zone because
Kleia runs that code, and the application compiles it in the background
at startup.

**Office documents are always read as text, extracted by the same module
(E17-11).** No provider reads a DOCX, XLSX, PPTX, ODT, ODS or ODP natively:
every model reads its text, extracted as Markdown (`ExtractedText.Text`),
between `<file>` delimiters and through the pipeline of text files (the
budget, the user's choice over it, summaries). A document keeps its
headings, lists and tables; a spreadsheet is one `## <sheet name>` heading
and one table per visible sheet, of the values the application cached, never
the formulas (a formula with no cached value is an empty cell); a
presentation is one `## Slide n` or `## Slide n: <title>` section per slide,
its text, then its speaker notes after a `Notes:` line. anydoc v0.2.5 writes
a single sheet without its name, slides without any boundary (a slide with
no title merges into the previous one) and speaker notes as a quote: the
wrapper crate builds anydoc with a small patch,
`tools/anydoc-wasm/patches/anydoc.patch` (`task anydoc:build` checks out the
pinned commit into `tools/anydoc-wasm/vendor`, ignored, and applies it),
rather than re-render anydoc's document model, whose renderer is private.
A sheet longer than `attachments.max_sheet_rows` (1000 rows by default) is
cut in the domain (`attachment.CapSheets`, on the Markdown): its header row
and its first rows, then `[sheet "Sales" truncated: 1000 of 5000 rows]`; the
sheets cut are kept with the message (`AttachmentPart.Sheets`, what the
model read when it was sent) and shown on the chip and the card. The row
limit cannot lift anydoc's own limits: anydoc reads a whole sheet part into
a tree before Kleia sees any row, and refuses a part of more than two
million XML nodes, so a sheet of more than about half a million cells (for
example 40,000 rows of 15 columns, or 200,000 rows of 4) is too large to
read and is refused when attached (`attachment.office_unreadable`); cutting
rows while anydoc parses would mean rewriting its XML reader, which we do
not. A document
is opened when it is attached: one the extractor cannot read is refused at
once (`attachment.office_unreadable`: no model could read it), one with a
password too (`attachment.encrypted`; an encrypted OOXML document is a
Compound File holding an `EncryptedPackage` stream, recognised by the
detector). The legacy binary formats (.doc, .xls, .ppt: Compound Files,
told apart by the names of their streams) are refused with
`attachment.legacy_office` {name, format}, asking to save them as .docx,
.xlsx or .pptx; anydoc reads them, but less faithfully, and they are the
formats of old macro viruses. Nothing in a document runs: anydoc only
parses XML and binary records, macro-enabled packages (.docm, .xlsm, .pptm,
recognised by the content type of their main part, and ODF packages
holding `Basic/` or `Scripts/` entries, recognised by the names of their
first entries) are refused as
`attachment.unsupported_type`, so that Kleia never hands back, through Open,
a file that could run code, and embedded objects and pictures are not read
(an OLE object is named, `Embedded object: Excel.Sheet.12`, never
extracted). Decompression bombs are stopped by anydoc's archive limits (an
entry declaring more than 128 MB, 512 MB in all, two million XML nodes per
part) and, below them, by the memory cap of the instance: either way the
document is unreadable, and Kleia goes on.

Alternatives: pure-Go PDF libraries (`ledongthuc/pdf` and its forks) are
the preference of the ticket, but the spike found their text far poorer
(broken word spacing, no tables, no structure, panics on damaged files) and
Office and legacy formats out of reach, which E17-11 needs; `pdfium` or
`poppler` bindings need cgo and native libraries per platform; an external
process (`pdftotext`) is not on every machine and widens the attack
surface. Risks: a young dependency (we pin a commit and keep the source of
what we embed; a new version is a rebuild and a review), the size of the
binary (+2.9 MB), a first compile of a few seconds (in the background, then
cached), and the performance of a Wasm interpreter, which we do not use
(the compiler is required: the interpreter is tens of times slower). A
fault in the module traps inside wazero: Kleia gets an error, never a
crash.

**A blob is held from its registration to the save of its message.** One
lock in the domain (`attachment.Keeper`) covers registering a blob until the
message that references it is saved, and deleting a conversation until its
orphan blobs are removed: a deletion never removes a held blob. An
attachment registered and never sent is deleted when the application quits,
and a sweep at startup deletes the blobs no message references, once older
than a grace period (one hour), which also covers a crash between the store
and the save. A derived blob (a summary) counts as referenced by the
messages that send it and as held with the registration of its bytes: the
sweep, the deletion of a conversation and the removal of an attachment
treat it as they treat the bytes.

## Consequences

- The disk use grows with the attachments; the same file attached again costs
  nothing. Blobs of deleted conversations go with them.
- Moving or editing the original file has no effect on a conversation.
- Between its registration and the save of its message, a blob is
  referenced by no message, only held in memory by the `Keeper`: a crash in
  that window leaves an unreferenced blob, which the startup sweep removes.
- A file dropped on the window (E17-5) reaches Go through the page in Wails
  v3.1.0, so page code can forge a drop: it gets no more than a registration
  by path, with the same protected-zone refusal and the same limits, and the
  drop target attribute only filters where the user may drop.
- Detection is limited to the formats listed in the detector; a new format is
  a new signature and a test.
- A summary is billed once, when the user asks for it, and stored for good
  with the conversation; a summary made and never sent is deleted with the
  attachment, or by the startup sweep.
- The text budget is checked per attachment; the share of a message's
  several long files in the context window is refined by E17-15, as is the
  estimate of a summary.
- `ports.TextExtractor` turns a PDF into text for the models that cannot
  read it (E17-10) and an office document into text for every model
  (E17-11); OCR (E13-5) reuses it. A
  `Transcriber` port is planned to turn audio (and the sound of a video)
  into text.
- The PDF limits of a request are counted per request for the PDFs only;
  their share of the request with the images and the context window is
  refined by E17-15. The page limit refuses a PDF; it never cuts one. The
  row limit cuts a sheet, never refuses it; a sheet too large for anydoc's
  limits is refused instead.
- The text of an earlier spreadsheet is extracted again for each request,
  cut to the current `max_sheet_rows`: changing the setting changes what
  the model reads of earlier messages, while their card keeps the cut of
  when they were sent.
- The patch of anydoc is ours to carry: a new version of anydoc is a
  rebuild, the patch applied again (or dropped once anydoc writes the same
  shapes), and a review.
- The wasm module is code Kleia did not write: its source and its
  dependencies are pinned, its licences listed in
  `tools/anydoc-wasm/NOTICE.md`, and rebuilding it is a reviewed change. The
  `audio` and `video` kinds exist from the start so that these can come
  later without a change of the model or of the stored data.
