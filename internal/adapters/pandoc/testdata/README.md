# pandoc-server answers (E25-9)

Every answer in `handwritten/` is **hand-written from the documented API
shape, to be replaced by a recording**: none of them was recorded from a
real pandoc-server. They follow pandoc-server's JSON API (`POST /`, which
the toolkit gateway posts to (ADR 0084), a JSON body `{"text": <the EPUB in
base64>, "from": "epub", "to": "json"}`, `Accept: application/json`): on
success `{"output": <the pandoc JSON AST, as a string>, "base64": false,
"messages": [...]}`, on a failed conversion `{"error": <message>}` with the
status 200. The AST follows pandoc-types 1.23 and the shape pandoc's EPUB
reader gives: an empty `Span` named after each spine file, the chapters'
`<section>` as `Div`.

| Answer | Stands for |
| --- | --- |
| `success_two_chapters.json` | a book with a title page and two chapters (level-1 headers), with a footnote, a sub-heading, a list, an image, raw HTML, a link and a code block |
| `success_images_only.json` | a book of scanned pages: images, no text |
| `conversion_error.json` | a book pandoc cannot read (status 200, `error`) |
| `binary_output.json` | an answer in base64, as for a binary output format: not what Kleia asks for |

No book is kept here: the tests build their EPUB zips.

`recorded/` holds answers of a real pandoc-server (`pandoc/core:3.11.0.0-alpine`,
`pandoc server`) behind the toolkit's Caddyfile, recorded on 2026-11-26:

| Answer | Stands for |
| --- | --- |
| `recorded/two_chapters.json` | an EPUB made by pandoc from two level-1 sections ("Arrival in Lyon", "The market"), with a title page |

It confirms the hand-written success shape (the `output` envelope, a `Span`
per spine file, chapters as `Div`).
