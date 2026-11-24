# Reading answers and documents

The assistant's answers, your notes, the help and the Markdown files you
preview or attach are all shown by the same reader. It formats headings,
lists, tables, quotes, code, math and diagrams.

## Code

A code block shows its language and is coloured in the light or dark theme
of the window. Its header has:

- **Copy code**: copies the code alone, without the language or the line
  numbers;
- **Wrap lines**: wraps long lines instead of scrolling sideways.

A long block shows its line numbers. Past 30 lines it is folded: click
**Show all lines** to unfold it and **Collapse** to fold it again. In a
`diff` block, added lines are green and removed lines red.

While an answer is being written, its code is shown as plain text. It is
coloured as soon as the block is complete.

## Tables

A wide table scrolls sideways and a long one keeps its header row in view.
Hover over a table and click **Copy table**: its rows are copied separated by
tabs, ready to paste into a spreadsheet.

## Math

Formulas written between `$$` signs are typeset, inside a sentence or on
their own line:

```md
The area of a circle is $$\pi r^2$$.

$$
\int_0^1 x^2 \, dx = \frac{1}{3}
$$
```

Formulas written as `\( … \)` and `\[ … \]`, as many models do, are typeset
too. A single `$` is never a formula, so "$5 or $10" stays text, and nor is
an escaped bracket such as `\[optional\]`. A formula that cannot be read is
shown as its source, in red.

## Diagrams

A `mermaid` code block is drawn as a diagram: flowcharts, sequence diagrams,
timelines, class diagrams and the other kinds Mermaid knows.

````md
```mermaid
graph TD
  Idea --> Draft --> Review --> Done
```
````

Switch between **Diagram** and **Source** to see what it was drawn from.
**Copy diagram source** copies the Mermaid text, and **Copy as SVG** copies
the drawing to paste into a document. A diagram that cannot be drawn is shown
as its source, with a notice.

A diagram is always drawn in Kleia's light or dark theme: its own settings
(`%%{init: …}%%`), styles that load a picture and image shapes are ignored.

## Callouts

A quote that starts with `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]` or
`[!CAUTION]` becomes a coloured callout with its title:

```md
> [!TIP]
> Press ⌘S to save a note.
```

## Copying an answer

Hover over a finished answer to show its actions below it:

- **Copy as Markdown** copies the answer as the assistant wrote it, with its
  formatting marks;
- **Copy as text** copies what you read, without the marks.

## Long documents

A note preview, a Markdown file and a Markdown attachment show:

- **Find in document**: the magnifier at the top right, or ⌘F (Ctrl+F) once
  you have clicked in the document. Each match is highlighted. Enter goes to
  the next one, Shift+Enter to the previous one, and Esc closes the search;
- **On this page**: when the document has at least three headings and the
  panel is wide enough, a table of contents beside the text. Click a heading
  to jump to it.

## What the reader never does

The text of an answer or a file can come from outside, for example a web
page the assistant read. The reader treats it as text:

- web page markup (HTML) is shown as is, never run;
- images from the Internet are not loaded, because their address could leak
  what you read. The reader shows `[image]` in their place;
- a link opens in your browser, never inside Kleia. A link to a footnote or
  to a heading of the same document scrolls to it instead;
- diagrams are drawn as images that run nothing and load nothing.

Everything the reader needs to colour code, typeset math and draw diagrams
ships with Kleia. Nothing is downloaded while you read.
