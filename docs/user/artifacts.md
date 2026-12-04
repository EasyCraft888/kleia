# Artifacts

Besides answering in text, the assistant can make you a file you keep: a
small **web page** that shows or computes something, a table you can sort, a
simulator, a chart. Such a file is an **artifact**. It is an ordinary file on
your disk: you can open it, move it, send it or delete it with your own
tools.

## Where the files land

A new artifact goes to the **artifacts folder**: `Kleia` in your Documents
folder, which Kleia creates the first time it makes a file. The assistant
reads and writes there without the folder being in your
[allowed folders](configuration.md#allowed-folders). Change it in
**Settings › Allowed folders** with **Change…**, or with `artifacts_folder`
in the [configuration file](configuration.md#artifacts-folder).

When you ask for another place, the assistant can write the file to one of
your allowed folders instead; the folders of your
[permissions](configuration.md#validation-rules) bound it as they bound any
file it writes.

A new artifact **never replaces a file**: when the name is taken, it gets a
number, as in `report (2).html`.

## The card

Each artifact shows in the conversation as a card with its name, its kind
and its size, and these actions:

- **View**, for a web page: the page runs inside Kleia, in a viewer;
- **Open**: the file opens in its default application, such as your
  browser;
- **Show in folder**: your file manager opens on the file.

When the file was moved or deleted since, the card says **This file is no
longer there.** and its actions are off.

The card is a result, not a step: with
[the answers only](interface.md#answers-only), it still shows under the
answer, as does the line of a page changed in place, while the code that
made the file and the other tool calls are hidden. A creation that failed
or was refused made no file and shows no card.

## Spreadsheets, documents and presentations

The assistant makes an Excel spreadsheet (`.xlsx`), a Word document
(`.docx`) or a PowerPoint presentation (`.pptx`) with
[Python](code.md#files-in-and-out), then writes the file the program made
as an artifact: it lands in the artifacts folder like a page, with its
record, and shows as a card to **Open** or **Show in folder**; Kleia has no
viewer for it. To change it, the assistant runs a program again and
replaces the whole file; a file you edited yourself is never overwritten
without asking, as below. A file made in a conversation that had read
[external content](external-content.md) keeps that mark, as a page does.

## Spreadsheets

Ask for a spreadsheet in your own words, such as "make me a budget
spreadsheet for the trip, one sheet for costs and one for who paid". The
assistant writes it with [Python](code.md#files-in-and-out): several sheets
if useful, amounts and dates as real numbers and dates rather than text,
totals as **formulas** (`=SUM(B2:B9)`), even from one sheet to another, and
number formats for amounts, percentages and dates. The card offers **Open**,
which opens the workbook in your spreadsheet application (Excel, Numbers,
LibreOffice), and **Show in folder**; Kleia shows no preview of it. Your
application computes the formulas when it opens the file.

To change it, ask, in the same conversation or another one: "add a row for
the train tickets". The assistant gives the workbook to a program as an
input, changes it and writes it back over **the same file**; the card
follows it.

A change keeps the values, formulas, styles, number formats, merged cells
and column widths. It **loses the charts, images and pivot tables you added
in your application**: the library the assistant uses does not carry them
over. The assistant is told to warn you when the workbook may hold some.

When you have saved the workbook in your application since the assistant
wrote it, Kleia asks before overwriting it, as
[for a page](#when-you-edited-the-page-yourself): **Write a new file beside
it** writes the change as a new file next to yours, such as
`budget (2).xlsx`, and leaves yours exactly as it is, charts included.
Changing a workbook you saved in your application also makes the
conversation **treated as having read [external content](external-content.md)**:
Kleia can no longer tell where its content comes from, as when
[reading a page back](#reading-a-page-back).

## Documents

Ask for a Word document, such as "write me a report on the quarter as a
Word document", and the assistant writes it with Python and the
`python-docx` library, then gives you its card: **Open** opens it in Word,
Pages or LibreOffice. It uses the built-in styles: a title, headings your
application lists in its outline or navigation pane, bulleted and numbered
lists, tables with a header row, bold and italic.

To change it, ask in a conversation, such as "add a summary at the end":
the assistant opens the file with Python, makes the change, and replaces it
in the same place. `python-docx` keeps the text, styles, lists, tables and
images it does not touch; it does not edit tracked changes or comments, and
a change around them may not keep them as Word shows them.

When you edited the document in your application since the assistant wrote
it, Kleia asks first, as [for a page](#when-you-edited-the-page-yourself):
**Approve** overwrites your version, **Write a new file beside it** writes
the change to a new document such as `report (2).docx` and leaves yours as
it is, and **Refuse** writes nothing. Kleia can no longer tell where the
content of a document you saved yourself comes from: the conversation that
changes it is treated as having read [external content](external-content.md),
as when it [reads a page back](#reading-a-page-back).

## Presentations

Ask for a presentation, such as "make me a deck on the quarter", and the
assistant writes it with Python and the `python-pptx` library, then gives
you its card: **Open** opens it in PowerPoint, Keynote or LibreOffice.

To use your own template, name its file in the conversation, such as "use
my template Brand.potx": a `.pptx` or `.potx` in one of your
[allowed folders](files.md). The assistant gives it to the program like any
other file; a template you downloaded makes the conversation treated as
having read [external content](external-content.md), like any downloaded
file. A template you name in the conversation is used for that deck.

To start every deck from the same template, choose it once as your
[default presentation template](configuration.md#presentation-template),
in **Settings › Allowed folders** with **Choose…**: the assistant then gives
it to the program unless you name another. It is read like any other file,
so a default template you downloaded also makes the conversation treated as
having read external content. Without a template, the deck uses the plain
default of `python-pptx`; so does a default template you deleted or that is
no longer in your allowed folders, and the assistant knows it.

Every slide uses a layout of the template (a title slide, title and
content, two contents, comparison, section header…), and every text,
chart, table and picture sits in a placeholder of that layout, where the
template puts it; charts are real charts you can edit in your application.
Text is never shrunk to fit: before writing the file, Kleia checks each
slide and refuses one whose text would not fit its placeholder or that
leaves the template's layouts; nothing is written, and the assistant
shortens a title to one line, splits the content into more slides or picks
another layout. Titles are kept to one line: one that wraps to a second
line runs past its placeholder.

To change it, ask in a conversation, such as "add a slide on next steps":
the assistant opens the file with Python, makes the change, and replaces it
in the same place; the slides it did not change are not checked again.
`python-pptx` keeps what it does not touch: animations, transitions and
speaker notes stay as they are, but the assistant does not edit them.

When you edited the presentation in your application since the assistant
wrote it, Kleia asks first, as
[for a page](#when-you-edited-the-page-yourself): **Approve** overwrites
your version, **Write a new file beside it** writes the change to a new
presentation such as `deck (2).pptx` and leaves yours as it is, and
**Refuse** writes nothing. The conversation that changes a presentation you
saved yourself is treated as having read
[external content](external-content.md), as for a document.

## Changing a page

Ask the assistant to change a page it made, in the same conversation or
another one, and it changes **the same file**: either a passage it copies
exactly from the page and replaces, or the whole page rewritten. The
conversation keeps one artifact, not one per change: the change shows as a
short line, such as **budget.html changed**, with **View**, and the page's
card shows its new size. A viewer open on the page loads the new version by
itself.

The change follows the same rules as a new page: nothing loaded from the
Internet. When the passage to replace is no longer in the page, or is in it
more than once, nothing is changed and the assistant is told so; it reads
the page again and retries. When the file was deleted, nothing is written.

## When you edited the page yourself

The page is your file: you can edit it with any tool. Kleia notices it,
since the file no longer matches the fingerprint of what it last wrote, and
**never overwrites your edits without asking**, whatever your permissions,
unless the tool is forbidden. The dialog says that the file was changed
outside Kleia since the assistant wrote it, names the file, and offers:

- **Approve**: the change is applied to the file as it is now. A replaced
  passage keeps the rest of your edits; a rewrite of the whole page
  overwrites them;
- **Write a new file beside it**: the change is written as a new file next
  to it, such as `budget (2).html`, with its own card, and your file stays
  exactly as you left it;
- **Refuse**: nothing is written.

It offers **Yes, this time** only: each change of an edited page asks again.

If you save the file while Kleia waits for your answer, Kleia writes
nothing, even after **Approve**: the assistant is told, reads the file again
and makes the change on your latest version.

## The viewer

The viewer runs the page in a closed frame: the page has **no network**. On
its own, it cannot load anything from the Internet, send what it shows
anywhere, or reach Kleia, your conversations or your accounts; it can only
ask Kleia to read data from the sites you allow (see below). Its scripts,
styles and images are all inside the file.

For the same reason, the assistant writes pages that hold everything they
need. A page that loads a script, a style sheet, a font, an image or a frame
from the Internet is refused before anything is written, and the assistant
writes it again with the resource inside. Links you click are fine.

Kleia adds nothing to the file and restricts nothing on disk: opened in your
browser with **Open**, the page runs like any page there, with the browser's
network.

## A page that reads data

A page that shows live data, such as prices or the weather, asks Kleia for
it: Kleia reads the address for the page and hands it the answer. Only
reading (a `GET`), over `http` or `https`. Kleia sends **no password, key or
cookie** with it, and never reads an address on your computer or your local
network, even through a redirect. One answer is at most 5 MB and 20
seconds, and one opening of the page makes 50 requests at most.

This works **only inside Kleia's viewer**: opened in your browser, the page
gets no answer.

The first time a page asks for a site, the viewer asks you, naming the page
and the site. Your answer is about the site's domain: `data.example.com` and
`api.example.com` are both `example.com`. A name with letters outside the
Latin alphabet is shown as Kleia reads it, in its `xn--` form (punycode):
a site imitating another with lookalike letters does not pass for it.

- **Allow this time**: the domain, until you close the viewer;
- **Allow example.com, don’t ask again**: Kleia saves a
  [permission rule](configuration.md#constraints) that lets pages read from
  this domain and its subdomains, without asking. It holds for every page
  Kleia made in a conversation without external content, now and later,
  even once the page changes; you find it in **Settings › Permissions**, on
  `artifact.fetch`, under **Domains**;
- **Refuse**: the page is told it may not read from it. Nothing is
  remembered.

For a page made in a conversation that read
[external content](external-content.md), or a page Kleia did not make or
that was changed outside Kleia, the viewer offers only **Allow this time**
and **Refuse**, and says why: such a page is asked about every domain, even
one your rules allow.

**Don’t ask again** is not offered either for a site that has no domain of
its own (`github.io` itself), or when your rules for `artifact.fetch` ask
for confirmation (a rule at `confirm`, the conversation's or `*`
included): it never loosens a rule you wrote. Your answer in the viewer is
the only question: a request you allowed is never asked about again in the
conversation.

A rule that forbids `artifact.fetch`, or forbids the domains outside its
own, refuses the page without asking.

Above the page, **This page can read from:** lists the domains your rules
allow it and those you allowed this time; the cross next to a domain revokes
it (for a rule, the domain leaves it, as in Settings › Permissions), and the
page asks again next time.

An `http` address is not encrypted: what the page reads that way can be
seen on the network. No credential travels with it.

## Reading a page back

A page made in a conversation that had read
[external content](external-content.md) may carry that content. So when a
conversation reads such a page back, whether the assistant reads it from
your folders or you attach it to a message, that conversation is treated as
having read external content too. The same goes for a page **changed
outside Kleia** since the assistant last wrote it: Kleia can no longer tell
where its content comes from. A page made in a conversation without
external content, unchanged since, is read like any of your files.

This holds whatever you chose in **Settings › Contamination**: no source
you turn off and no tool you except spares it. A page keeps the mark when a
conversation without external content changes it, and there is no way to
mark a page as trusted.

## What Kleia keeps

For each artifact, Kleia keeps a short record: where the file is, its kind,
the conversation that made it, a fingerprint of what it wrote, and whether
that conversation had read [external content](external-content.md). Never
the content of the file: the [journal](validation.md#what-the-journal-keeps) keeps its path, its
kind, its size and its fingerprint.

- In [incognito](incognito.md), the file is written and no record is kept.
- Deleting a conversation deletes the records of its artifacts. The files
  stay where they are: they are yours.

## Permissions

Making an artifact is automatic by default, as creating a file is: it never
replaces anything. Like any tool, you can make it ask for your confirmation,
or forbid it, in **Settings › Permissions** with the pattern
`artifact.create`. Changing an artifact is automatic too, with the pattern
`artifact.update`: it only rewrites a file Kleia wrote, and asks first when
you edited it.
A page reading data is automatic too, with the pattern `artifact.fetch`:
the viewer's question is your consent, and never asked again in the
conversation. Its **Domains** are those "don’t ask again" saved; forbidden,
every page is refused.

## A page with script, from a conversation with external content

A conversation that has read [external content](external-content.md) may
have been steered into writing a page whose script does harm once you open
it. So when such a conversation writes, or changes, a page that holds script (a
`<script>` element, an `onclick`-style handler, a `javascript:` link), Kleia
asks you first, **whatever your permissions**, unless the tool is forbidden.
The dialog says, in Kleia's own words, that the page contains script and
that the conversation has read external content, and names the script it
found. It offers **Yes, this time** only: no "For this session" and no
"Yes, always, even in contaminated conversations" covers it, so the next
such page asks again. Refused, nothing is written. The
[journal](validation.md#what-the-journal-keeps) notes that the action was
asked for this reason.

A page without script follows your usual permissions, and a conversation
without external content writes pages with script as before.
