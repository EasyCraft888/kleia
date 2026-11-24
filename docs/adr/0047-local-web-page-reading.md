# 0047 – Local web page reading

- Status: accepted
- Date: 2026-11-24

## Context

The web search module (E9) gives the model a title, an address and a short
snippet per result. To answer from a page, the model needs its text. The
reading tool must keep Kleia's local-first posture, and its address comes
from the model, which may have read hostile content.

Options considered:

- **A hosted reader service** (Jina Reader, Firecrawl's API, Tavily
  extract): no code, but every address the assistant reads goes to a third
  party, and the service sees what the user researches.
- **A self-hosted reader** (Firecrawl, Crawl4AI): private, but a second
  runtime (Node or Python, a headless browser) to ship and supervise with a
  desktop application.
- **A library inside the binary**: private, nothing to run beside Kleia;
  pages built by scripts are not rendered.

## Decision

- A `ports.WebFetch` port (address → final address, title, main text) with
  one adapter, `internal/modules/websearch/webpage`, that downloads the page
  and extracts its main text with
  [go-trafilatura](https://github.com/markusmobius/go-trafilatura)
  (Apache-2.0), the Go port of Trafilatura. Its tool, `websearch.fetch`,
  belongs to the web search module: on when the module is on.
- **Only public addresses.** A literal local host (`localhost`, loopback,
  private, link-local, unspecified, shared address space…) is refused before
  anything is sent, and the client checks the address it actually connects
  to, after DNS and on every redirect, so a public name resolving to a local
  address is refused too. The client uses no proxy. At most 5 redirects.
- **Bounded.** A request timeout, a 5 MiB response cap, only HTML and plain
  text; the model receives at most 20,000 characters and is told when the
  page is longer.
- The tool's effects are a side effect (the address leaves the machine) and
  untrusted output (the conversation is tainted), so it goes through the
  security core like every tool (ADR 0005). Failures reach the model as
  fixed texts, never the server's body.

## Consequences

- Reading a page needs no account, no key and no service beside Kleia; the
  address goes only to the site that hosts the page.
- The binary grows by about 6 MB (the extractor and its date and language
  parsers).
- A page rendered by scripts gives "no readable text". A headless-browser
  fallback can be added later behind the same port, only when the
  extraction finds too little.
- A service the user runs on their own network cannot be read through this
  tool. A user who needs it would need an explicit allow-list, which is a
  new decision.
