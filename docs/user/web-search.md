# Web search

With the web search module, Kleia can look things up on the web while it
works for you. The model sends a query to the search provider you choose,
[Brave Search](https://brave.com/search/api/) (the default),
[Tavily](https://tavily.com) or your own [SearXNG](https://docs.searxng.org)
instance, and reads back a numbered list of results, each with its title, its
source address and a short extract.

## Turn it on

The module is off until you enable it: Kleia never queries a third party
before you have chosen to.

Open **Settings › Modules and plugins › Web search**, switch **Enabled** on,
choose the **Search provider**, then **Save**.

The change applies from your next message, without restarting Kleia; turning
the module off removes the tool from the model the same way. Changing the
provider applies from the next search.

### With Brave Search (recommended)

Brave Search searches its own index of the web. It needs a free account and
an API key; its free plan covers everyday use.

1. Create an API key on the
   [Brave Search API dashboard](https://api-dashboard.search.brave.com).
2. Choose **Brave Search** as the search provider and paste the key in
   **Brave Search API key**.

The key is kept in your system's keychain, never in the configuration file.
Without a key, the model is told to add it in the settings.

### With Tavily

Tavily is a search service: it needs an account and an API key.

1. Create an API key on [Tavily](https://tavily.com).
2. Choose **Tavily** as the search provider and paste the key in
   **Tavily API key**.

If you set up web search before Brave Search was available, Kleia keeps
searching with Tavily; the **Search provider** list stays empty until you
pick one.

The key is kept in your system's keychain, never in the configuration file.
Without a key, the model is told that web search is not configured and that
you need to add the key in the settings.

### With SearXNG (advanced)

[SearXNG](https://docs.searxng.org) is a free, open-source search engine you
run yourself: it asks several search engines for you and gathers their
results. It needs no account and no key.

1. Run an instance, for example with Docker:

   ```sh
   docker run -d --name searxng -p 8080:8080 searxng/searxng
   ```

2. Enable its JSON output: in the instance's `settings.yml` (in the container,
   `/etc/searxng/settings.yml`), add `json` to the formats, then restart it:

   ```yaml
   search:
     formats:
       - html
       - json
   ```

3. Choose **SearXNG (self-hosted)** as the search provider and enter the
   address of the instance in **SearXNG address**, for example
   `http://localhost:8080`.

Without an address, the model is told to set it in the settings. If the JSON
output is not enabled, the instance refuses the request and the model tells
you how to enable it.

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

## Reading a page

A search result only carries a short extract. To answer from the page itself,
the model can read it: Kleia downloads the page and extracts its main text on
your computer (its title, its address and its body, without menus, cookie
banners or footers). No reading service sees the address. In the
conversation, each read appears as a tool block, like a search.

What Kleia reads, and what it does not:

- only **web pages**, in HTML or plain text: a PDF, an image or a file to
  download is not read;
- never an address on **your computer or your local network** (`localhost`,
  `192.168.…`, your router, the services of your network…), even when a page
  redirects to one: the model is told Kleia does not read it;
- at most **20,000 characters** of a page: the model is told when the page is
  longer;
- a page built entirely by scripts has no text to read, and the model is told
  so.

The page is [external content](external-content.md), like search results.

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

Only the search query is sent to the provider: to Brave Search or Tavily
with your key and the number of results asked for, or to your SearXNG
instance, which then queries the search engines it is set up with. Nothing else from the
conversation goes with it.

To read a page, its address is sent to the site that hosts it, the way your
browser would, with a generic name that does not identify you.

Each search and each page read is an action that leaves your machine: unless
you set it to automatic, Kleia asks you before it runs (see
[Validate actions](validation.md)).

## Results are external content

Search results come from web pages anyone can write: they are
[external content](external-content.md). Once the model has read them, the
conversation is marked as such, and every later search or action that
changes something asks for your confirmation, for this one call only, until
the end of the conversation.
