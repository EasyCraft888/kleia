# Landing page logos

Logos of the services, models, programs and systems Kleia works with,
shown on the landing page to identify them. They are served with the page:
nothing is fetched from a third party. Each logo is a trademark of its
owner, used only to identify the product.

Full-colour files live here. The marks a brand only publishes in black are
not files: they are inline `<symbol>`s in `index.html` (`#l-<name>`),
painted with `currentColor` so they stay visible on the dark theme.

| Logo | Source | License of the file |
|---|---|---|
| `claude`, `gmail`, `outlook`, `apple-mail`, `asana`, `atlassian`, `clickup`, `linear`, `paypal`, `slack`, `stripe`, `hubspot`, `airtable`, `calendly`, `n8n`, `intercom`; symbols `openai`, `openrouter`, `lmstudio`, `ollama`, `notion`, `github`, `miro` | The app's own logos, `frontend/src/shared/assets/brands/` (sources there); one-colour marks painted with the brand colour of that README | as listed there |
| `canva`, `playwright`, `windows`, `linux`; symbols `attio`, `granola` | [svgl](https://github.com/pheralb/svgl) `static/library/<name>.svg` (`attio-light`, `granola-light`), `width`/`height` removed | MIT (repository) |
| `python` `#3776AB`, `git` `#F03C2E`, `bash` `#4EAA25` (`gnubash`), `pandoc` `#4093DA`, `webassembly` `#654FF0`, `brave` `#FB542B`, `searxng` `#3050FF`; symbols `apple`, `mcp` (`modelcontextprotocol`), `markdown` | [Simple Icons](https://github.com/simple-icons/simple-icons) 16.38.1 `icons/<name>.svg`, painted with the Simple Icons brand colour | CC0 1.0 |

monday.com and Close have no logo in these sources: the page shows their
initial in a plain tile rather than an imitation of their mark.

A new logo must be a plain SVG with a `viewBox`, no script, no event
attribute, no external reference (`href` only to `#ids`).
