# Incognito mode

Incognito mode lets you work without leaving traces on this computer. It is
off every time Kleia starts: it is never remembered from one launch to the
next.

## Turn it on or off

In the header of the conversation, click the **Incognito mode** button (the
ghost icon). While the mode is on, the button is pressed, the window takes a
violet tint and a bar at the top of the window says **Incognito is on** and
lists the switches in effect. The bar is shown on every screen, settings
included. A screen reader announces the change.

Turning incognito on or off **always starts a new conversation**. The
conversation you were in is not changed, and an incognito conversation is
discarded when the mode ends: nothing is kept of it. An incognito
conversation is never in a [project](projects.md#conversations-in-a-project).

## The three switches

In **Settings › Incognito**, three switches say what incognito turns off:

- **Audit log**: tool calls are not recorded in the audit journal.
- **History**: the conversation is kept in memory only. It is never listed,
  searched or saved, and it is lost when incognito ends.
- **Logs**: nothing is written to the application log.

Whatever the switches, an incognito conversation is never indexed for
[semantic search](semantic-search.md): even kept with the **History**
switch off, it is never found by meaning.

All three are on by default. A change is saved at once, but it applies the
next time incognito is turned on: the switches in effect are the ones the
mode had when you turned it on, and the bar shows exactly those.

## What still happens

Incognito stops the recording, not the checks:

- permissions, argument checks, approvals and timeouts apply exactly as
  usual: Kleia still asks you before an action that needs your approval;
- the assistant can still search its [memory](memory.md), but **no memory
  is saved**: it is told it cannot remember anything during an incognito
  conversation, even one kept in your history and reopened after incognito
  is turned off, and nothing reaches the memory list nor the semantic search;
- costs are still counted, so your monthly budget keeps working, but without
  the conversation they belong to: they appear as an anonymous “incognito”
  line;
- with a remote provider, your messages still go to that provider, as in any
  conversation.

## What is lost

With the switches on, an incognito conversation cannot be found afterwards,
and the journal can no longer tell what Kleia ran during it. Turn a switch
off if you prefer to keep that layer, before turning incognito on.
