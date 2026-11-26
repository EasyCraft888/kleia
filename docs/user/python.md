# Python scripts

The **Python** module lets the assistant run a short Python script it
writes, to compute rather than guess: the total of a column, an average, a
date difference, a conversion. It is off until you turn it on in
**Settings › Modules**.

## What a script can do

A script runs in Python 3 with its standard library only (`csv`, `json`,
`statistics`, `decimal`, `fractions`, `datetime`, `re`…). Nothing can be
installed, and libraries such as numpy or pandas are not available. The
assistant gets what the script prints, cut at 64 KiB per output.

A script runs inside Kleia, not as a program of your computer:

- it sees **none of your folders**: a path of your computer, a path that
  climbs out of its own space or a link to one are all refused;
- it has **no network**: it cannot open a connection, to the internet or to
  your own computer;
- it has a private `/tmp` for its scratch files, **discarded** when the
  script ends; the assistant is told so, and never gets their content.
  It holds 256 MiB of files at most;
- it stops at **256 MiB of memory** and after **60 seconds**. Stopping the
  conversation stops it too. Two scripts run at once at most: a third,
  from another conversation, waits for one of them to end;
- `time.sleep` returns at once: a script cannot wait.

## Why it runs without asking

Since a script reads nothing of yours and changes nothing, it runs on its
own: no approval window. What it prints does not count as
[external content](external-content.md): the script is the assistant's own.
A rule of yours still wins: set `python.run` to "Ask" in
[the levels](validation.md#setting-the-levels) to approve every script.

For a script that must work on your files or run a program, the assistant
uses [Bash](programs.md#bash) instead, which asks every time.

The journal of actions keeps each script, its exit code and the size of
its output.
