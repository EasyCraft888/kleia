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

## Downloaded files

A file you downloaded from the Internet is external content too, even inside
an allowed folder. Kleia recognises it by the mark your system puts on
downloads, or because it is in your Downloads folder. When the assistant
reads such a file, or finds text in it, the conversation is treated as
containing external content, with the same rules as above.

## What you can do

- Carefully read every action proposed after an email or a web page has been
  read.
- When in doubt, refuse: Kleia carries on without running the action.
- To start again from a clean slate, open a new conversation.

## In Kleia's answers

The model's answers never display an image loaded from the Internet, nor
any HTML code: a remote image could be used to leak information without your
knowing. Links open in your browser, never inside Kleia.
