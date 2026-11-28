# Brand logos

Logos of the external services Kleia talks to, shown next to their names
(`shared/ui/brand-icon.tsx`). They are bundled with the app: nothing is
fetched at runtime. Each logo is a trademark of its owner, used only to
identify the service.

| File                                                                                                  | Source                                                                                                                                                            | License of the file |
| ----------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| `openai.svg`, `openrouter.svg`, `lmstudio.svg`, `ollama.svg`                                          | [LobeHub lobe-icons](https://github.com/lobehub/lobe-icons) (`@lobehub/icons-static-svg`), `width`/`height`/`style` removed                                       | MIT                 |
| `claude.svg` (the Anthropic provider)                                                                 | [LobeHub lobe-icons](https://github.com/lobehub/lobe-icons) 1.106.0 `icons/claude-color.svg`, `<title>`, `width`/`height`/`style` removed                         | MIT                 |
| `gmail.svg`                                                                                           | [svgl](https://github.com/pheralb/svgl) `static/library/gmail.svg`                                                                                                | MIT (repository)    |
| `outlook.svg`                                                                                         | [svgl](https://github.com/pheralb/svgl) `static/library/microsoft-outlook.svg`                                                                                    | MIT (repository)    |
| `asana.svg`, `atlassian.svg`, `clickup.svg`, `linear.svg`, `paypal.svg`, `slack.svg`, `stripe.svg`    | [svgl](https://github.com/pheralb/svgl) `static/library/<name>.svg` (`asana-logo.svg` for Asana), XML prolog, comments and `width`/`height` removed               | MIT (repository)    |
| `notion.svg`, `github.svg`, `hubspot.svg`, `airtable.svg`, `miro.svg`, `calendly.svg`, `intercom.svg` | [Simple Icons](https://github.com/simple-icons/simple-icons) 16.38.1 (`icons/<name>.svg`), `<title>` and `role` removed                                           | CC0 1.0             |
| `n8n.svg`                                                                                             | [Simple Icons](https://github.com/simple-icons/simple-icons) 16.31.0 (`icons/n8n.svg`), `<title>` and `role` removed                                              | CC0 1.0             |
| `apple-mail.svg`                                                                                      | [Wikimedia Commons `Mail_(iOS).svg`](<https://commons.wikimedia.org/wiki/File:Mail_(iOS).svg>), reduced to its two paths and gradient (Inkscape metadata removed) | Public domain       |

Every logo is shown in its brand's own colours (`shared/ui/brand-icon.tsx`),
so it is recognised at a glance:

- the full-colour files (Claude, Gmail, Outlook, Apple Mail, Asana,
  Atlassian, ClickUp, Linear, PayPal, Slack, Stripe) are shown as they are;
- the one-colour marks are painted with the brand's colour, from the Simple
  Icons data unless noted: HubSpot `#FF7A59`, Airtable `#18BFFF`, Calendly
  `#006BFF`, n8n `#EA4B71`, Intercom `#1F8DED` (its product blue; Simple Icons lists
  `#6AFDEF`);
- the marks a brand only publishes in black (OpenAI, OpenRouter, LM Studio,
  Ollama, Notion, GitHub, Miro's navy `#050038`) take the text colour, so
  they stay visible on a dark theme.

A new logo must be a plain SVG with a `viewBox`, no script, no event
attribute, no external reference (`href` only to `#ids`).
