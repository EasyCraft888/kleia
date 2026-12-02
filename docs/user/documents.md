# Documents

When you attach a PDF, an image or an Office document, Kleia reads its
text so that the model can work on it. Kleia has no reader of its own: the
text of PDF, Office and image files is extracted by the
[Kleia toolkit](toolkit.md), a service you run. **Settings › Documents**
says whether the toolkit reads your documents, and lets you turn it on or
off.

Without the toolkit, Kleia reads a PDF or an image only through a model
that takes it as an attachment (see
[Images and PDF documents a model reads](configuration.md#images-and-pdf-documents-a-model-reads)),
and reads no Office document.

## What the toolkit reads

The section names the types of document the toolkit reads: **PDF**
(scanned ones too, by OCR), **Images**, **Office** (Word, Excel,
PowerPoint and their OpenDocument counterparts) and **E-books** (EPUB books
of your [indexed folders](semantic-search.md#epub-books)). There is nothing
to choose per type, and no other reader to add.

The same reader serves the documents you attach, the files of the allowed
folders the assistant [reads](files.md#reading-documents), the folders you
index for [semantic search](semantic-search.md#pdf-and-office-documents)
and the [attachments of the emails](semantic-search.md#attachments) you
index.

## The Kleia toolkit

The Kleia toolkit is a service you run, by default on this computer at
`http://127.0.0.1:8765`; its address is `toolkit.url` in the configuration
file (see [Self-hosted toolkit](toolkit.md) to install it).

By default nothing reads your documents. Click **Use the Kleia toolkit**
to have it read them; the [setup wizard](configuration.md) of the first
launch offers the same choice. The change is saved at once and applies to
the next document you attach. **Stop reading documents** turns it off
again.

While nothing reads a type of document, a document of that type is refused
when you attach it, with a message naming its type and pointing to
**Settings › Documents**. A PDF is the exception: it is kept, for a model
that reads PDFs itself, and its chip says that its text could not be read;
sent to a model that does not read PDFs, it is refused with the same
message.

When the toolkit does not answer, a document it should read is refused
with a message saying that the server did not answer: nothing else reads
it in its place.

## Documents that leave this computer

On this computer the toolkit sends nothing away: Kleia asks nothing. When
its address is another computer, the section shows **Leaves this
computer**, and **Use the Kleia toolkit** first asks you to confirm that
your documents will be sent to it: **Use the toolkit** saves the choice,
**Cancel** leaves everything as it was. Kleia keeps the date of your
consent and does not ask again for this address. The consent covers the
documents you attach, those the assistant reads, those of your indexed
folders and the attachments of your indexed emails.

You are not asked when you marked the toolkit as yours with
`toolkit.trusted: true`:

```yaml
toolkit:
  url: http://192.168.1.20:8765
  trusted: true
```

The toolkit can be chosen without your consent, when you wrote its
address in the configuration file by hand: the section then says that it
reads nothing until you give your consent. Click **Give consent** to see
the same question and let it read your documents. Kleia only records a
consent when you confirm it in this window, and a new toolkit address asks
for it again.

## In the configuration file

The choice is saved in the configuration file under `documents`, which you
can also edit by hand:

```yaml
documents:
  provider: kleia_toolkit
  consented:
    kleia_toolkit: 2026-11-26T09:00:00Z
```

`provider` is who reads your documents: `kleia_toolkit`, the only reader,
or nothing at all when the line is absent. Any other value makes the file
invalid. `consented` holds the date of your consent to a toolkit on
another computer. Each change of the reader writes one line to Kleia's
log.

Earlier versions of Kleia chose a list of readers for each type of
document, under `documents.routes`. Kleia no longer reads that table: at
the first launch it removes it from the file and tells you once. If the
table sent a type of document to `kleia_toolkit`, the toolkit keeps
reading your documents (`provider: kleia_toolkit` is written for you);
otherwise nothing reads them until you choose the toolkit.
