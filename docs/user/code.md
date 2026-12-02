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
  usually fixes its code and runs it again.

## What a program can and cannot do

Each run starts a fresh Python, which disappears once the run ends. Nothing
is kept from one run to the next.

A program **cannot**:

- read or write the files of your computer;
- reach the Internet or your local network;
- start another program, or a command;
- reach Kleia itself: your conversations, your settings, your accounts.

It can use the Python standard library and the libraries Kleia ships with:
`numpy`, `pandas`, `matplotlib`, `openpyxl`, `XlsxWriter`, `python-docx`,
`python-pptx`, `lxml` and `pillow`. Nothing else can be installed; a program
that imports another library gets an error, and the assistant does without
it.

## Limits

A run is stopped, and the assistant is told why, when it:

- runs longer than **120 seconds**;
- needs more than **1 GiB** of memory;
- prints more than **64 KiB** of text.

The assistant can run at most **10** programs to answer one message,
sub-agents included.

The first run after Kleia starts takes a few seconds longer: Python and its
libraries are loading. The next ones start at once.

## Permissions

Running Python is automatic by default: a program changes nothing outside
itself. Like any tool, you can make it ask for your confirmation, or forbid
it, in **Settings › Permissions** with the pattern `code.run`.

If Python cannot start on your computer, the assistant is told so and
answers without it.
