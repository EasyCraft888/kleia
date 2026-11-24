# 0046 – Rich Markdown rendering: code, math, diagrams

- Status: accepted (amends [0006](0006-embedded-user-documentation.md) in part)
- Date: 2026-11-24

## Context

The shared reader of ADR 0006 rendered plain GitHub Markdown. The best
assistants go further, and users expect it from Kleia:

- code blocks with their language, syntax highlighting and a copy button;
- math typeset from LaTeX;
- diagrams drawn from Mermaid source;
- callouts, tables that copy as rows, and a long answer that streams without
  flicker.

Two of these produce markup that does not come from the Markdown tree. KaTeX
turns a formula into HTML, and Mermaid turns a diagram into SVG. ADR 0006
says the reader never interprets raw HTML from the model, so both need an
explicit decision. The 2026-11-23 audit (K-15) also plans a strict CSP for
the application document, and the reader must not stand in its way.

Options considered:

- **Render nothing beyond GFM**: safe, but far behind the products users
  compare Kleia with (UX audit, U-8).
- **Load the libraries from a CDN**: smaller binary, but the reader would
  need the network and a third party would see what is read.
- **Bundle the libraries, generate the markup from trusted code under strict
  settings, and isolate the diagram as an image.**

## Decision

The third option. In `shared/ui/markdown`:

- **Code** is highlighted by Shiki with its JavaScript regex engine, so no
  WebAssembly is needed. The engine, its two themes and each grammar are lazy
  chunks of the bundle. Tokens become React elements and their colours are
  set through the CSSOM, never through markup.
- **Math** is `$$…$$`, inline or as a block, plus `\(…\)` and `\[…\]`, which
  become `$$`. A single `$` is never math, so prices stay text. A `\[…\]`
  with no TeX in it (`\[optional\]`, `\[1\]`) is an escaped bracket, as
  Markdown exports write it, and stays text. Code, fenced, indented or
  inline, is never rewritten.
  - KaTeX renders it through `rehype-katex`, loaded on the first formula, with
    `trust: false`. That means no `\href`, `\url`, `\includegraphics` or HTML
    extension.
  - Macro expansion and sizes are bounded.
  - A formula that does not parse shows as its source and never throws.
  - The KaTeX HTML is the only HTML the reader accepts that is not built from
    the Markdown tree. It comes from KaTeX's own code, never from the text.
- **Diagrams** come from a closed ```` ```mermaid ```` fence.
  - Mermaid is a lazy chunk. It runs with `securityLevel: 'strict'` and
    `htmlLabels: false`, so it produces no `foreignObject`.
  - Mermaid draws in the live document, to measure text, before any of
    Kleia's cleaning. So the source itself cannot be trusted to configure or
    style that drawing:
    - its configuration directives (`%%{init}%%`) are dropped, and its front
      matter keeps only its title;
    - Mermaid's `secure` list locks the theme, its CSS and variables, the
      fonts, the label settings and the label sanitiser against any
      directive that would get through;
    - CSS functions that fetch (`url(`, `image-set(`…) and `@import` are
      broken in the source, so a `style` or `classDef` line loads nothing;
    - image shapes (`@{ img: … }`) are disabled;
    - Mermaid's own label sanitiser drops every tag and attribute that
      loads (`img`, `style`, `src`, `href`…).
  - DOMPurify then cleans the SVG with its SVG profile. It forbids `a`,
    `image`, `use`, `foreignObject` and `script`, every `href`, and any CSS
    `@import` or `url()` that is not a `#` reference.
  - The result is shown as an `<img>` from a `data:` URL. An SVG shown as an
    image runs no script and loads nothing, whatever survived the cleaning.
  - A diagram that cannot be drawn shows as its source.
- **Nothing is fetched from the network**: every library, font and grammar
  ships in `frontend/dist`.
- The other rules of ADR 0006 still hold:
  - raw HTML is shown as text;
  - dangerous URLs are neutralised;
  - no remote image is loaded;
  - no link navigates the WebView.
- **Streaming**:
  - The text is split into its top-level blocks, and only the last block
    renders again on each chunk.
  - Half-written syntax in that block is closed: bold, code span, formula,
    a link whose address is still coming.
  - Code and diagrams wait for their fence to close before they are
    highlighted or drawn.
  - This resolves the consequence ADR 0006 left open.

## Consequences

- An answer, a note or a Markdown file can show highlighted code, math and
  diagrams. None of them can run a script, load a remote resource or
  navigate the app.
- The binary grows by the bundled libraries. The main chunk only grows by the
  Markdown parsers. Shiki, KaTeX and Mermaid load the first time a reader
  needs them.
- The future strict CSP (K-15) needs three things:
  - `img-src data:` for diagrams;
  - `font-src 'self'` for the KaTeX fonts;
  - `style-src 'self' 'unsafe-inline'` for Mermaid, which writes a `<style>`
    element and `style` attributes into the live document while it draws.
  KaTeX and highlighting need nothing more: React applies their styles
  through the CSSOM, which a strict `style-src` allows. The CSP will also be
  the last guard of the drawing step, which runs before the cleaning.
- Help pages stay GFM that VitePress renders. Callouts use the GitHub alert
  syntax VitePress already reads. A help page must not rely on math or
  diagrams until the docs site enables them.
