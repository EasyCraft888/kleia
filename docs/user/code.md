# Python

When a question needs a calculation, Kleia can write a short Python program,
run it, and read what it gives back: totals, averages, a group-by over a
table, a date difference, a chart. The figures in its answer then come from
the program, not from the model's head.

## What you see

Each run appears in the conversation as a **code.run** tool block. Under it,
Kleia shows:

- the **Python code** the assistant wrote;
- its **Output**, what the program printed;
- its **Result**, the value of its last line;
- its **Error**, when the program failed. The assistant reads it too, and
  usually fixes its code and runs it again;
- **In**, the files the program read, by the path the assistant gave;
- **Out**, the files it made, by name and size, as in `deck.pptx · 48 kB`.
  They are kept for this conversation only, and have no Open or Save
  button: to keep one, the assistant writes it, for instance as an
  [artifact](artifacts.md) (see [the write step](#files-in-and-out)).

A run without files shows neither, and a run that made nothing shows no
**Out**. Like the rest of the block, the files are hidden when the
conversation shows [the answers only](interface.md#answers-only).

## What a program can and cannot do

Each run starts a fresh Python, which disappears once the run ends. Nothing
is kept from one run to the next.

A program **cannot**:

- read or write the files of your computer, except the copies described
  below;
- reach the Internet or your local network;
- start another program, or a command;
- reach Kleia itself: your conversations, your settings, your accounts.

It can use the Python standard library and the libraries Kleia ships with:
`numpy`, `pandas`, `matplotlib`, `openpyxl`, `XlsxWriter`, `python-docx`,
`python-pptx`, `lxml` and `pillow`. Nothing else can be installed; a program
that imports another library gets an error, and the assistant does without
it.

## Files in and out

A program can work on your files, and make new ones, such as a spreadsheet
of totals from a CSV export, a Word document or a PowerPoint deck.

**Files in.** The assistant names the files the program needs. Kleia reads
each one as the assistant reads a file: only from your
[allowed folders](configuration.md#allowed-folders) or the
[artifacts folder](artifacts.md#where-the-files-land), and within the folders
of your [permissions](configuration.md#validation-rules) for `code.run`. A
file outside them is refused, and the program does not run. The program
gets a **copy** of each file, in its folder `/in`; your file is never
changed. Two files of the same name get distinct names, as in
`sales.csv` and `sales (2).csv`.

A file you [downloaded](external-content.md), or an
[artifact](artifacts.md#reading-a-page-back) made in a conversation that had
read external content, counts as external content: the conversation is
treated as having read it, as when the assistant reads that file itself.

**Files out.** The assistant names the files the program writes, in its
folder `/out`. Once the run ends, Kleia keeps those files **in memory, for
this conversation only**, and tells the assistant their name and size. A
file the program leaves in `/out` without the assistant naming it is
dropped, and the assistant is told so.

**The write step.** Nothing reaches your disk until the assistant writes
the file, in a second step: as an ordinary file in one of your allowed
folders, or as an [artifact](artifacts.md), such as a spreadsheet card in
the conversation. That write is a tool call of its own, with your usual
permissions, confirmations, folders and [journal](validation.md#what-the-journal-keeps),
and an artifact you edited yourself is never overwritten without asking.
The files a program made are forgotten when you delete the conversation,
and when Kleia quits; another conversation cannot write them. Kleia keeps
at most **200 MiB** of them, all conversations together: past it, the
oldest are forgotten first, and the assistant runs the program again to
make one it still needs.

The [journal](validation.md#what-the-journal-keeps) keeps the paths of the
files a run read, and the names and sizes of the files it made, never their
content.

## Limits

A run is stopped, and the assistant is told why, when it:

- runs longer than **120 seconds**;
- needs more than **1 GiB** of memory;
- prints more than **64 KiB** of text;
- writes files over **50 MiB**, all together, among those it names: none is
  kept.

A run does not start when one of its files is over **20 MiB**, or all of
them together over **50 MiB**.

The assistant can run at most **10** programs to answer one message,
sub-agents included.

The first run after Kleia starts takes a few seconds longer: Python and its
libraries are loading. The next ones start at once.

## Permissions

Running Python is automatic by default, as reading a file is: a program
changes nothing outside itself. Like any tool, you can make it ask for your
confirmation, or forbid it, in **Settings › Permissions** with the pattern
`code.run`, and bound the folders its files are read from.

If Python cannot start on your computer, the assistant is told so and
answers without it.
