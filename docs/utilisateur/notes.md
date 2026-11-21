# Notes

Ask the assistant to write, read, edit or find your notes: "take a note:
*ask the notary about the deed*", "what did I write about the garden?",
"add *call the neighbour* to my house note", "list my latest notes". A
note has a title and a body written in Markdown (headings, lists, bold…).

The assistant can create a note, read it, change its title, replace its
content or add a paragraph at its end, search your notes (titles and
content, whatever the case) and list them, the most recently changed first.
It does not delete notes: delete the file yourself if you want to.

The assistant works on your notes on its own, without asking for your
validation, unless you changed that rule in the
[configuration](configuration.md#regles-de-validation). After it has read
content from outside (see [External content](contenu-externe.md)), every
change asks for your validation first.

## Where your notes live

These are Kleia's own notes, kept on your computer as plain text files: one
Markdown file per note, in the `notes` folder of the `data` folder of
Kleia's application folder:

- macOS: `~/Library/Application Support/Kleia/data/notes/`
- Windows: `%AppData%\Kleia\data\notes\`
- Linux: `~/.config/Kleia/data/notes/`

They are not encrypted: anyone who can open your files can read them. Open
them with any text editor or Markdown app, back them up, or sync the folder
like any other.

## The note files

A note file is named after the title the note had when it was created
(`call-the-notary.md`; `ideas-2.md` when `ideas.md` is taken). It is not
renamed when the title changes.

The file starts with a short header between two `---` lines, then the note
itself:

```md
---
id: n4k2m7qxa
title: Call the notary
created: 2026-11-22T09:30:00Z
updated: 2026-11-22T09:30:00Z
---
Ask about the **deed** of the house.
```

- `id` is how the assistant refers to the note: leave it as it is.
- `title` is the note's title; `created` and `updated` are the dates of its
  creation and of its last change by the assistant.
- Lines you add to the header (`tags: [home]`…) are kept when the assistant
  changes the note.

## Editing the notes by hand

The assistant rereads the folder every time, so your edits count at once:

- edit a note's text, or its title in the header, with any editor;
- drop a Markdown file (`.md`) into the folder: it becomes a note, titled
  after its first `# ` heading or, without one, its file name. It gets a
  header the next time the assistant changes it.

Files whose name starts with a dot, and files that are not `.md`, are not
notes.
