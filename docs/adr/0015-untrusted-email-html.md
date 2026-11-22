# 0015 – Rendering untrusted email HTML

- Status: accepted
- Date: 2026-11-21

## Context

The Emails panel (E10-4) shows the messages of the user's accounts. The HTML
of an email is written by its sender: it is untrusted content. Rendered as
is, it could run scripts in the interface (which holds the Wails bindings),
submit forms, navigate the window, or load remote resources — tracking
pixels, remote images and stylesheets that tell the sender when and where
the message was read. The backend returns the HTML exactly as sent
(`email.Message.HTML`); rendering it safely is the interface's job.

## Decision

The reading view renders an email's HTML in three layers, each enough on
its own against scripts:

- **A frame with an empty sandbox**: an `iframe` with `sandbox=""` — no
  `allow-*` token, ever — fed through `srcdoc`. No script runs, no form is
  submitted, nothing navigates, and the document has an opaque origin: it
  cannot reach the interface or its bindings.
- **A Content-Security-Policy first in the document's head**: a
  `<meta http-equiv="Content-Security-Policy">` with
  `default-src 'none'; style-src 'unsafe-inline'; img-src data:`, before
  anything of the message. Nothing remote is loaded, whatever the sanitizer
  missed.
- **DOMPurify**, pinned to an exact version in `frontend/package.json`,
  with its defaults (no script, no event handler, no `meta`, no `base`...)
  and a hook that:
  - removes every link address (`href`, `xlink:href`, `action`,
    `formaction`, `ping`); the URL of a link is kept visible as its `title`,
    so links are inert but readable;
  - removes every URL that is not `data:` from `src`, `srcset`,
    `background`, `poster`, which drops `cid:` sources too;
  - replaces every non-`data:` `url(...)` with `none` in `style`
    attributes and `style` elements, and drops the whole content of a
    `style` element (or the whole `style` attribute) that contains a
    backslash (a CSS escape such as `u\72l(` or `@\69mport`),
    `image-set`/`-webkit-image-set` (which take bare strings), `@import` in
    any form, or a `url(` left unrewritten;
  - removes the SVG presentation attributes that take a reference (`fill`,
    `stroke`, `filter`, `mask`, `clip-path`, `marker-start`, `marker-mid`,
    `marker-end`, `cursor`) when they point to anything but a local
    `#fragment`.

  The sanitizer is the first barrier against remote content; the CSP is
  the second.

A message without HTML shows its text as plain text, outside any frame.

Remote content is **never** loaded in V0: there is no per-message toggle.
The reading view says so in one line. Attachments are described (name,
type, size), never downloaded; `cid:` inline images are not shown.

## Consequences

- Reading an email cannot run code nor tell the sender it was read.
- Messages that rely on remote images or stylesheets look degraded; a
  "load remote content" choice would be a new decision.
- The sandbox and the CSP are enforced by the WebView, not by the jsdom of
  the tests: the frontend scenarios check the attributes and the sanitized
  document, and the WebView's enforcement is checked by hand with a hostile
  message.
- The frame has no same origin, so it cannot be sized to its content: it has
  a fixed minimum height and scrolls.
- `SafeHtml` lives in `features/email` until a second feature needs it.
