# Documents

When you attach a PDF, an image, an Office document or another file, Kleia
reads its text so that the model can work on it. **Settings › Documents**
chooses, for each type of document, which modules read it and in what order.

## The modules of each type

The section lists five types: **PDF**, **Images**, **Office** (Word, Excel,
PowerPoint and their OpenDocument counterparts), **E-books** (EPUB books of
your [indexed folders](semantic-search.md#epub-books)) and **Other**. Under each
type, its modules are tried from top to bottom: when one cannot read a
document (it does not read this type, it is not configured, or it finds no
text, as in a scanned PDF), the next one is asked. Kleia never adds a
module by itself.

Each module shows its state: **Ready**, **Not configured** (its program,
key or address is missing) or **Needs an account**. A module marked
**Leaves this computer** sends the documents to a service outside your
computer.

By default, no type has a module: Kleia has no reader of its own, and
reads no document until you choose a module for its type, the
[Kleia toolkit](#the-kleia-toolkit) first: **Use the Kleia toolkit** sets
it for every type at once.

The list offers `vision` (a vision model), `mistral_ocr`
(Mistral OCR) and `docling` (a docling-serve you host). They are marked **Leaves this
computer**, so Kleia asks your consent before they read anything, and show
**Not configured** for now: this version has no form to configure them yet.

The list also offers the **Kleia toolkit**, always **Ready**: it reads PDFs,
scanned PDFs, images, Office documents and EPUB books on the toolkit you run (see
[The Kleia toolkit](#the-kleia-toolkit)).

## Change the order

- **Add to …**: choose a module in the list under a type, then click the
  button to add it at the end.
- The arrows move a module up or down: the first one is asked first.
- The bin removes a module from the type.

Every change is saved at once and applies to the next document you attach.

When no module reads a type, a document of that type is refused when you
attach it, with a message naming its type and pointing to
**Settings › Documents**. A PDF is the exception: it is kept, for a model
that reads PDFs itself, and its chip says that its text could not be
read; sent to a model that does not read PDFs, it is refused with the same
message.

## Documents that leave this computer

The first time you add a remote module, to any type, Kleia asks you to
confirm that your documents will be sent to it: **Add the module** saves
the change, **Cancel** leaves the list as it was. Kleia keeps the date of
your consent and does not ask again for this module, even for another type.
The consent covers the documents you attach, those of the folders you
index for [semantic search](semantic-search.md#pdf-and-office-documents),
the [attachments of the emails](semantic-search.md#attachments) you index,
and the files of the allowed folders the assistant
[reads](files.md#reading-documents): all are sent to the module.

A remote module can be listed without your consent, when you wrote it in
the configuration file by hand: it then shows **Waiting for your consent**
and reads nothing, the next module of the type is asked instead. Click
**Give consent** to see the same question and let it read your documents.
Kleia only records a consent when you confirm it in this window.

## The Kleia toolkit

The Kleia toolkit is a service you run, by default on this computer at
`http://127.0.0.1:8765`; its address is `toolkit.url` in the configuration
file. It reads the text, the layout and, by OCR, the scans of PDFs, images
and Office documents.

**Use the Kleia toolkit** sends every type of document to the toolkit
alone, and saves the lists at once like any other change. On this computer
the toolkit sends nothing away: Kleia asks nothing and sends no key. When
its address is another computer, the toolkit is marked **Leaves this
computer** and Kleia asks your consent first, as for any remote module,
unless you marked it as yours with `toolkit.trusted: true`:

```yaml
toolkit:
  url: http://192.168.1.20:8765
  trusted: true
```

When the toolkit does not answer, a document it should read is refused
with a message saying that the server did not answer: Kleia never
sends it to another module in its place.

## Reset to defaults

**Reset to defaults** gives back the default lists, which have no module:
documents are no longer read until you choose one again. The consents you
gave are kept.

## In the configuration file

The lists are saved in the configuration file under `documents`, which you
can also edit by hand:

```yaml
documents:
  routes:
    pdf: [kleia_toolkit]
    office: [kleia_toolkit]
    image: [kleia_toolkit]
    other: []
  consented:
    cloud_ocr: 2026-11-26T09:00:00Z
```

`routes` gives the module ids of each type, in order (`kleia_toolkit` is
the Kleia toolkit); without it, Kleia uses its default lists, with no
module. An id that is no module of this version of Kleia is left out of
its type, which then reads with its next module, and Kleia's log names it;
the section shows the lists without it. So does `embedded`, the built-in
reader of earlier versions: a file that still names it loads, and its
types read with their other modules or not at all. `consented` holds the date of your consent to each
remote module. A type other than `pdf`, `image`, `office` and `other` makes
the file invalid. Each change of the lists writes one line to Kleia's log,
with the module ids only.
