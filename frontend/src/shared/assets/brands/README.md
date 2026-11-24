# Brand logos

Logos of the external services Kleia talks to, shown next to their names
(`shared/ui/brand-icon.tsx`). They are bundled with the app: nothing is
fetched at runtime. Each logo is a trademark of its owner, used only to
identify the service.

| File | Source | License of the file |
|---|---|---|
| `anthropic.svg`, `openai.svg`, `openrouter.svg`, `lmstudio.svg`, `ollama.svg` | [LobeHub lobe-icons](https://github.com/lobehub/lobe-icons) (`@lobehub/icons-static-svg`), `width`/`height`/`style` removed | MIT |
| `gmail.svg` | [svgl](https://github.com/pheralb/svgl) `static/library/gmail.svg` | MIT (repository) |
| `outlook.svg` | [svgl](https://github.com/pheralb/svgl) `static/library/microsoft-outlook.svg` | MIT (repository) |
| `notion.svg`, `github.svg`, `linear.svg`, `hubspot.svg`, `airtable.svg`, `stripe.svg`, `atlassian.svg`, `clickup.svg`, `asana.svg`, `miro.svg`, `calendly.svg`, `intercom.svg`, `paypal.svg` | [Simple Icons](https://github.com/simple-icons/simple-icons) 16.38.1 (`icons/<name>.svg`), `<title>` and `role` removed | CC0 1.0 |
| `apple-mail.svg` | [Wikimedia Commons `Mail_(iOS).svg`](https://commons.wikimedia.org/wiki/File:Mail_(iOS).svg), reduced to its two paths and gradient (Inkscape metadata removed) | Public domain |

A new logo must be a plain SVG with a `viewBox`, no script, no event
attribute, no external reference (`href` only to `#ids`).
