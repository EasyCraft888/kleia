# Notes

Ask the assistant to write, read, edit or find your notes: "take a note:
*ask the notary about the deed*", "what did I write about the garden?",
"add *call the neighbour* to my house note", "list my latest notes". A
note has a title and a body written in Markdown (headings, lists, bold…).

The assistant can create a note, read it, change its title, replace its
content or add a paragraph at its end, search your notes (titles and
content, whatever the case), list them, the most recently changed first, and
delete them.

The assistant works on your notes on its own, without asking for your
validation, except to delete one: a deletion cannot be undone, so it always
asks first. You can change these rules in the
[configuration](configuration.md#validation-rules). After it has read
content from outside (see [External content](external-content.md)), every
change asks for your validation first.

## The notes panel

Click **Notes** in the sidebar to open your notes in the side panel: every
note with the date of its last change, the most recent first. Type in the
search field to keep only the notes whose title or text contains what you
typed, whatever the case; each result shows an extract of the text.

Click a note to open it; **New note** starts an empty one. **All notes**
takes you back to the list.

## Editing a note

A note has a title and a text written in Markdown, shown as is, in a
fixed-width font. Switch to **Preview** to see it formatted (headings,
lists, bold, links, code, math, diagrams…), and back to **Edit** to change
it. **Split** shows the text and its formatted preview together: beside it
when the panel is wide, below it otherwise. Drag the line between them to
resize them; the preview follows as you scroll the text. Links open in your
browser; images are not loaded. See [Reading answers and
documents](reading.md) for everything the preview formats.

Your changes are saved only when you click **Save** or press ⌘S (Ctrl+S);
until then, the editor says **Unsaved changes**. What you save applies at
once, without the assistant and without validation, and the assistant reads
the new text the next time it opens or searches your notes.

Kleia never drops unsaved changes without asking: going back to the list,
opening another note or closing the panel first asks whether to discard
them. Choose **Keep editing** to stay on the note.

**Delete**, at the top of the editor, deletes the note and its file for
good, after you confirm, and takes you back to the list.

## When a note changed meanwhile

If the assistant changes the note you are editing before you save, Kleia
does not overwrite its change: saving says the note changed since you opened
it, and your text stays in the editor. Choose:

- **Reload** to see the note as it is now, discarding your text (Kleia asks
  you to confirm first);
- **Keep editing** to keep your text, for example to copy what you want to
  keep before reloading.

When the note you have open changes and you have no unsaved changes, the
editor simply shows the new version.

## In the conversation

When the assistant creates, reads or edits a note, its answer shows the note
as a card: its title, the date of its last change and, for a note it read,
the start of its text.
A list or a search of the assistant shows the notes found. Click **Open**,
or a note of the list, to open it in the side panel.

The assistant's scratchpad is not a note. To keep it as one, use **Save as
note** under its block (see [The scratchpad](interface.md#the-scratchpad)).

The panel follows every change, yours or the assistant's, and your edits of
the note files when you come back to Kleia.

## Transcribing a meeting

Ask the assistant to transcribe a recording in your allowed folders, an
audio or a video file ("transcribe meeting.m4a and summarise it"). It is
transcribed on this computer, nothing is uploaded, and the transcript is
saved as a note, "Transcript of meeting.m4a", one line per passage with its
time (`[00:12:40] …`). The assistant then has the transcript to summarise
it, or to answer your questions about it.

A long recording takes a while: the tool's block shows how far it is, and
stopping the conversation stops it. The speech model, its size and the
language are chosen in **Settings › Transcription**, where you download the
model the first time. A recording longer than the module's limit (240
minutes by default, in **Settings › Modules › Meeting transcription**) is
refused. What was said is [external content](external-content.md).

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
  creation and of its last change in Kleia, by you or by the assistant.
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

Kleia notices that a note you have open changed from its `updated` date
only. A hand edit that leaves the `updated` line as it is does not show in
the editor until you open the note again, and saving the note in Kleia
replaces it.
