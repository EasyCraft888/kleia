# Memory

With the memory module, Kleia remembers durable facts you tell it — a
preference, who someone is, a habit — and finds them again in later
conversations. When you say “Paul is the head of the finance team”, the
model can save it; a week later, when you ask to book a meeting with Paul,
it can search its memory and use what it saved.

## What is remembered

The model saves a fact when you state one that will still matter later:
your preferences, your contacts and their roles, your habits. Facts about
other people are saved like facts about you. The model is told never to
save a secret (a password, an API key, a card or account number).

Each save is a tool block in the conversation: expand it to read what was
remembered (line breaks and repeated spaces are kept as a single space). Saving the same text twice in the same project (or outside any) keeps a single memory.

The model searches its memory with a few keywords, whatever their case and
accents: “comite” finds “Comité”. It receives the matching memories as a
numbered list, five by default.

## Where memories are kept

Memories are kept on this computer, in Kleia's database. But a memory the
model finds is sent to the model with the rest of the conversation: with a
remote provider (Anthropic, OpenAI, OpenRouter), it leaves your machine for
that provider, like your messages do.

During an [incognito](incognito.md) conversation, no memory is saved: the
assistant can still search its memory, but anything it tries to remember is
refused, and nothing is kept.

Your memory can also be searched by meaning, once you add it to a scope of
the [semantic search](semantic-search.md#your-memory).

## View and delete memories

Open **Settings › Modules and plugins › Memory**. Below the module's
settings, the list shows every memory with the day it was saved.

To forget one, click **Delete** next to it, then confirm. Deleting is
permanent, but it only removes the memory: a conversation where the text
was said or saved still shows it. Deleting a conversation does not delete
the memories saved in it.

With projects, **Project** keeps the memories of one project, or of none,
and each memory's project menu moves it (see
[Projects](projects.md#notes-tasks-and-memory)).

## Turn it off

The module is on by default. To stop the model from saving and searching,
switch **Enabled** off on the same page, then **Save**: the change applies
from your next message. Your memories are kept, and you can still view and
delete them while the module is off.

## Permissions

Both tools, `memory.save` and `memory.search`, are Automatic: they run
without asking you. You can change this in **Settings › Permissions** (see
[Validate actions](validation.md)).

In a conversation that contains [external content](external-content.md) — an
email, a web page, search results — a text written by someone else could try
to make the model remember something false. There, every save asks for your
confirmation, for that call only, and shows the text that would be
remembered: read it before you approve.
