# 0067 – EPUB through the toolkit

- Status: accepted; superseded in part by
  [0084](0084-toolkit-gateway-over-grpc.md) (the proxy's route: EPUB goes
  through the toolkit gateway)
- Date: 2026-11-26
- Amends: [0065](0065-self-hosted-toolkit.md) in part (a fourth toolkit
  service, pandoc-server) and [0066](0066-local-sources-in-the-index.md) in
  part (a chunk's `chapter`)

## Context

[ADR 0066](0066-local-sources-in-the-index.md) indexes the documents of the
user's folders through the `document_analysis` router
([ADR 0057](0057-provider-choice-per-capability.md)), and expects EPUB to
"only need the router to read it". No module of the router reads an EPUB:
docling-serve, the toolkit's converter
([ADR 0065](0065-self-hosted-toolkit.md)), takes PDF, images and Office
documents only. Kleia ships no document reader since E38-18, and an EPUB is
a zip of XHTML whose structure (the spine, the navigation, the encryption
manifest) is a reader's work.

A book is made of chapters, not pages: the location a passage needs is its
chapter, where a PDF gives its page.

## Decision

**The toolkit converts EPUB with pandoc-server.** The toolkit
(`compose.yaml`) gets a fourth service, `pandoc`: the pinned
`pandoc/core` image running `pandoc server` (port 3030 inside the network,
a conversion timeout of 300 s instead of its 2 s default, a health check on
`GET /version`). The proxy routes `POST /v1/convert/epub` to it, prefix
stripped (pandoc-server's `POST /`), and starts only once it is healthy.
The toolkit still has one base URL and one health route.

**A document type `ebook`.** `ports.DocumentEbook` is a type of the routing
table, listed in the Documents settings; `docrouter.TypeOf` maps
`application/epub+zip` to it. EPUB stays out of attachments
(`attachment.KindOf` unchanged).

**The toolkit's module reads `ebook`.** The module `kleia_toolkit` sends an
EPUB to `<toolkit>/v1/convert/epub` with pandoc-server's JSON API
(`{"text": <base64 bytes>, "from": "epub", "to": "json"}`, `Accept:
application/json`) and reads the pandoc AST from the answer's `output`;
the other types still go to docling-serve. The module `docling` of a
user's own docling-serve does not read `ebook`. Wherever a routing table
sends every type to the toolkit (the setup wizard, "Use the Kleia
toolkit"), `ebook` is sent there too. The toolkit not consented while
remote leaves `ebook` not configured, as any other type.

**Chapters are the level-1 headers.** The AST is split at each level-1
header: a chapter's title is the header's plain text; the text before the
first header is a chapter with no title. `ports.ExtractedText.Chapters`
carries them. The indexer chunks chapter by chapter, a chunk never spanning
two chapters, and `ports.KnowledgeMeta.Chapter` is the chunk's chapter
title, `""` for none. The SQLite index stores it in an additive column,
Qdrant in a payload field when not empty (amending ADR 0066's page); like
the page, it is shown, never a filter. A `knowledge.search` result gives
the chapter.

**DRM is checked by Kleia, without reading the book.** Before anything is
sent, the toolkit's module reads the EPUB's zip central directory, never
its content: a `META-INF/rights.xml`, or a `META-INF/encryption.xml` that
encrypts a content document (fonts excepted: font obfuscation is not DRM),
is `ports.ErrDocumentEncrypted`. The indexer reports it
`knowledge.document_encrypted`, nothing is uploaded.

Everything else of ADR 0066 applies unchanged to `.epub`: the limits, the
fingerprint, the consent, the retry and the "Not indexed" list.

## Consequences

- One more image to pull with the toolkit (pandoc is small next to
  docling-serve), and one more route on the proxy.
- A book whose chapters are not level-1 headers (titles in `h2`, or no
  heading at all) is indexed as one or a few untitled chapters: its text
  is searchable, its chapters are not named.
- A user's routing table saved before this change has no module for
  `ebook`: its books are listed "Not indexed" with
  `document_analysis.not_configured` until the type gets a module in the
  Documents settings.
- MOBI, AZW and image-only books are not read.

## Alternatives rejected

- **An EPUB reader in Kleia**: a reader in the binary is what E38-18
  removed; parsing the spine and XHTML is the toolkit's job.
- **EPUB through docling-serve**: it does not read EPUB.
- **A chapter number instead of its title**: a number means nothing without
  the table of contents; the title is what the user recognises.
- **Letting pandoc report DRM**: pandoc reads an encrypted book as garbled
  text or fails late; the zip directory says it at no cost, before any
  upload.
