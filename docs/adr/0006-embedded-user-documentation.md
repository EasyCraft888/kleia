# 0006 – Embedded user documentation and Markdown rendering

- Status: accepted (location and language amended by [0040](0040-user-guide-language-and-layout.md); rich rendering and streaming amended by [0046](0046-rich-markdown-rendering.md))
- Date: 2026-11-21

## Context

The user must find help in the application, offline, next to the screen
concerned (for example from the validation window). The same help must also
be readable on the documentation site (VitePress).

Besides, the interface displays Markdown coming from the model: the agent's
answers, summaries, note contents. This text is not trusted (see the section
"Security: prompt injection" of the specifications): it can contain HTML,
`javascript:` links or remote images used to exfiltrate data in their URL.

Options considered for the help:

- **Embedding a second VitePress site** and opening it in a window: simple,
  but in a different style from the application, with no link to the active
  screen, and a second application to ship.
- **Writing the help as React components**: integrated, but unreadable
  outside the application and tedious to write.
- **Shared Markdown, two renderings**: the same files serve the site and the
  application, which displays them with its own components.

## Decision

- The help is written in Markdown in `docs/utilisateur/`, in strict GFM: no
  front matter, no Vue component, one level-1 title per page, relative links
  to `.md` files. `sommaire.json` gives the order of the pages to both
  renderings.
- The frontend imports these files at build time (`import.meta.glob`): they
  are embedded in the binary with `frontend/dist`, without Go code.
- The `help` feature displays them in the application and exposes a
  `page#section` target for contextual help. Anchors follow the VitePress
  rule: the same link works in both renderings.
- A single Markdown reader, `shared/ui/markdown` (react-markdown and
  remark-gfm), serves the help as well as the model's answers. It is safe by
  default:
  - raw HTML is never interpreted;
  - dangerous URLs (`javascript:`, `data:`…) are neutralised;
  - no remote image is loaded: only the images provided by the caller
    (embedded resources) are displayed, the others become an inert link;
  - no link navigates in the WebView: each click is handed to the caller,
    which opens the system browser or a help page.

## Consequences

- A help page is proofread on the site and in the application; the VitePress
  build (dead links) and the frontend tests (table of contents, links
  between pages) both check it.
- Each interface ticket updates the help page concerned.
- The model's answers can neither execute a script, nor load a remote
  resource, nor take the user out of the application.
- The rendering goes over the whole text again on each chunk received from
  the stream; to be optimised (splitting into blocks) if long answers slow
  down.
- Later, a `help` module will be able to expose the same help to the agent:
  embedded content, hence trusted, without tainting the conversation.
