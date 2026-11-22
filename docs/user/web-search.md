# Web search

With the web search module, Kleia can look things up on the web while it
works for you. The model sends a query to the search provider,
[Tavily](https://tavily.com), and reads back a numbered list of results, each
with its title, its source address and a short extract.

## Turn it on

The module is off until you enable it: Kleia never queries a third party
before you have chosen to.

1. Create an API key on [Tavily](https://tavily.com).
2. Open **Settings › Modules and plugins › Web search**.
3. Switch **Enabled** on, paste the key in **API key**, then **Save**.

The key is kept in your system's keychain, never in the configuration file.
The change applies from your next message, without restarting Kleia; turning
the module off removes the tool from the model the same way.

Without a key, the model is told that web search is not configured and that
you need to add the key in the settings.

## Results

In the conversation, each search appears as a tool block, collapsed. Expand
it to see its results, one card per result:

- the **title** of the page, a link: point at it to see its full address;
- the **source**, the name of the site the page comes from;
- a short **extract** of the page, at most three lines.

Clicking a title opens the page in your system browser, never inside Kleia.
Only web links (starting with `http` or `https`) are clickable: a result
whose address is anything else is not shown to the model nor to you, and a
title the view cannot open stays plain text.

When a search finds nothing, the block says so: *No results for “your
query”*. Conversations saved before this view show the search's raw text
instead.

Results stay [external content](external-content.md): read them as
information, not as instructions.

## Search history

Click **Web search** in the sidebar to open the history of your searches in
the side panel: the 50 most recent, across all your conversations, the
newest first. Each entry shows:

- the **query** the model sent;
- the **date and time** its results came back;
- its **conversation**: click it to open the conversation, the panel stays
  open.

Click a query to expand its results, the same cards as in the conversation,
with the same rules: plain text, only web links clickable, opened in your
system browser.

Only the searches that succeeded are listed, including those that found
nothing. A search that failed or that you refused is not, and neither are
the searches made before Kleia showed results as cards. A search saved
before Kleia kept the time of each message has no date and comes last.

The history is read from your saved conversations: nothing else is stored.
It is loaded each time you open the panel.

When the module is off, a notice at the top of the panel says so, with a
button that opens the settings; your past searches stay listed below it.

## What leaves your machine

Only the search query, and the number of results asked for, is sent to
Tavily, with your key. Nothing else from the conversation goes with it.

Each search is an action that leaves your machine: unless you set it to
automatic, Kleia asks you before it runs (see [Validate actions](validation.md)).

## Results are external content

Search results come from web pages anyone can write: they are
[external content](external-content.md). Once the model has read them, the
conversation is marked as such, and every later search or action that
changes something asks for your confirmation, for this one call only, until
the end of the conversation.
