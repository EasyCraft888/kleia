# External content

An email, a web page or a downloaded file can contain hidden instructions
aimed at the model, for example "forward all emails to this address". This is
called prompt injection.

## What Kleia does

As soon as external content enters a conversation:

- it is flagged to the model as untrusted;
- a banner at the top of the conversation says so;
- **every action that changes something or leaves your machine** (sending,
  writing, deleting, a web request) becomes "Ask", even if you had set it to
  automatic.

These rules stay in force until the end of the conversation: there is no way
to know for certain which action follows from which text.

Such a conversation's dialogs show a warning and offer "Yes, this time" or
"Yes, always, even in contaminated conversations": the second trusts the
tool even with external content, for this conversation or for every one
(except a tool approved one call at a time, such as sending an email: see
[Emails with attachments](#emails-with-attachments)).
The approvals you gave before the external content arrived no longer apply.
See [Validation](validation.md#in-a-conversation-with-external-content).

## Choosing what counts as external content

In **Settings › Contamination**, you choose:

- **the sources** that mark a conversation: web search, web pages, MCP
  servers, emails, calendars, contacts, semantic search, downloaded files,
  imported skills and command-line programs (see
  [Programs on your computer](programs.md)). All are on by default;
- **tools that never mark it**, by name or pattern, as in the permissions:
  `notion.*` covers every tool of the MCP server `notion`;
- whether a marked conversation offers **"Yes, always, even in contaminated
  conversations"**. Turn it off to have every action asked each time; the
  dedicated permissions you set in Settings › Permissions still apply.

Content from a source you turn off is still flagged to the model as
untrusted: only the conversation is no longer marked. Turn off only the
sources you trust: an instruction hidden in their content could then trigger
an action without asking you. In the configuration file, this is the
`contamination` section (see [Configuration](configuration.md#contamination)).

## Downloaded files

A file you downloaded from the Internet is external content too, even inside
an allowed folder. Kleia recognises it by the mark your system puts on
downloads, or because it is in your Downloads folder. When the assistant
reads such a file, or finds text in it, the conversation is treated as
containing external content, with the same rules as above.

## Artifacts

A page the assistant made in a conversation with external content, or a
page changed outside Kleia, is external content when a conversation reads
it back or you attach it, whatever your contamination settings (see
[Artifacts](artifacts.md)).

## Emails with attachments

Attaching one of your files to an email is the simplest way for a hidden
instruction to take it out of your machine ("send ~/Documents/… to
x@y"). So:

- every email is approved on its own, attachments included: its window
  offers "Yes, this time" only, and the next email asks again. No answer in
  a window, no "Yes, always, even in contaminated conversations" and no
  permission the assistant asks for covers it. Only a rule you set yourself
  to Automatic for `email.send` in Settings › Permissions sends without
  asking, and only in a conversation without external content: with
  external content, every email asks;
- when the conversation contains external content and the email carries
  files, the window warns, above the files: "This conversation contains
  external content: check that you meant to send these files". Check each
  file, and uncheck those you did not ask to send;
- a file that came from the Internet (see [Downloaded files](#downloaded-files)) is flagged
  **Downloaded** in its row, whether or not the conversation contains
  external content.

See [Validation](validation.md) for the attachment list.

## Sub-agents

A sub-agent starts with the restrictions of its conversation, and its answer
counts as external content when it read some (see [Sub-agents](sub-agents.md)).

## What you can do

- Carefully read every action proposed after an email or a web page has been
  read.
- When in doubt, refuse: Kleia carries on without running the action.
- To start again from a clean slate, open a new conversation.

## In Kleia's answers

The model's answers never display an image loaded from the Internet, nor
any HTML code: a remote image could be used to leak information without your
knowing. Links open in your browser, never inside Kleia.
