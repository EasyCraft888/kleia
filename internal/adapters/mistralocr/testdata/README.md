# Mistral OCR cassettes (E38-7)

Every cassette in `handwritten/` is **hand-written from the documented API
shape, to be replaced by a recording**: none of them was recorded from the
real API. They follow Mistral's OCR reference (`POST /v1/ocr`, an answer of
`pages[]` with `index`, `markdown`, `images` and `dimensions`, then `model`,
`document_annotation` and `usage_info.pages_processed`) and the error bodies
of Mistral's API (`message` alone for the gateway's 401 and 429, the
`object: "error"` envelope for 422 and 500).

| Cassette | Stands for |
| --- | --- |
| `ocr_pdf_invoice` | a two-page scanned PDF, one Markdown text per page |
| `ocr_image_receipt` | a PNG image, one page |
| `ocr_pdf_blank_pages` | a three-page PDF whose pages hold no text |
| `error_401` | a key the API refuses |
| `error_422_bad_document` | a document the API cannot process |
| `error_429` | the rate limit |
| `error_500` | a server failure |

No document is kept here: the scenarios read the extractor's test documents
(`internal/acceptance/testdata/documents`) or generate their images.
Recordings of the real API go in `recorded/`, made by a human with a real
key, and replace the hand-written cassettes they stand for.
