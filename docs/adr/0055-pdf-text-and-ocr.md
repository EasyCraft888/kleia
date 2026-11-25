# 0055 – PDF text and OCR: pdftotext first, behind a port

- Status: accepted
- Date: 2026-11-25
- Supplements: [0053](0053-allowlisted-cli-runner.md)

## Context

The assistant must read the text of PDF files in the allowed folders, and of
scans and images through OCR (E13-5). Kleia already embeds an extractor for
the PDF attachments ([ADR 0030](0030-attachments.md), `docextract`), small
and always there. poppler's `pdftotext` gives a better text on real
documents (columns, tables with `-layout`, ligatures, odd encodings) and
reads only the pages asked for, but must be installed. The ticket's owner
asked for the best extractor, wherever it comes from, behind a port so it
can change.

## Decision

**Two ports.** `ports.PDFReader` (`ReadPDF(path, PageRange)`) reads a text
layer; `ports.OCR` (`OCRImage`, `OCRPDF` with an optional output) recognises
text. Both take a path the module already checked with `fsguard`, and
return `ports.PDFText`: the pages, the first page's number, and which
extractor read them. The module (`internal/modules/pdf`) knows nothing
else.

**pdftotext when installed, the embedded extractor otherwise.** The adapter
(`internal/adapters/pdftext`) runs `pdftotext -layout -enc UTF-8` on the
file with `-f` and `-l` for the range, prints to standard output, and
splits the pages at their form feeds; without it, it reads
the file (64 MiB at most) with the embedded extractor and keeps the range.
The model is told which one read the text.

**OCR by tesseract and ocrmypdf.** An image goes to tesseract, printing to
standard output; a PDF to ocrmypdf:

```text
tesseract IMAGE stdout -l LANG
ocrmypdf -l LANG --skip-text --sidecar TMP/text.txt --pages RANGE -- IN OUT
```

The text is read from the sidecar, the output is a temporary file unless
the user asked for a searchable copy. A
file is a PDF by its first bytes, never its name. The language is the
module's `ocr_language` setting (tesseract's codes, `eng` by default),
which a call may override.

**Through the runner of the CLI tools.** Every program is located once,
run without a shell, with a few variables of the environment, a timeout
and a capped output ([ADR 0053](0053-allowlisted-cli-runner.md)). The model
never passes them arguments: the module builds them.

**Three tools.** `pdf.read` and `pdf.ocr` read and run on their own;
`pdf.ocr_save` writes a new PDF (never over an existing file), asks, and
shows the command in the approval window. A call reads at most 50 pages and
gives the model at most 60 000 characters, and says when it cut. Every
result is untrusted, of a new taint source `document`.

## Consequences

- Better text where poppler is installed, still a text everywhere.
- Replacing either extractor is an adapter change.
- OCR needs tesseract (and ocrmypdf for PDFs) and their language data; the
  settings page says which programs are installed, and a missing one is
  `cli.binary_missing`.
