# 0043 – A catalog of well-known MCP servers

- Status: accepted
- Date: 2026-11-24

## Context

Adding an MCP server (E8-8) means knowing its package, the exact name of
its token variable or header, and its address. Few users know these, so
most of them never plug in a server. Some servers come up again and again
for an executive assistant: Notion, GitHub, Linear, a CRM, a browser.

## Decision

- Kleia ships a **catalog of presets** in `internal/adapters/mcpcatalog`, as
  plain Go data (no file to parse, checked by the compiler and by a test).
  A preset is a pre-filled `ports.MCPServerConfig` plus the inputs the user
  types (an environment variable or a header, secret or not, with an
  optional prefix such as `Bearer `).
- Adding a preset **goes through `MCPService.Add`**: same validation, same
  keychain, same security core. Once added, a preset is an ordinary MCP
  server; nothing remembers where it came from.
- Every local package is **pinned to an exact version** (`pkg@1.2.3`,
  `pkg==1.2.3`), never `latest`. An update is a reviewed commit, and a test
  refuses an unpinned package.
- The catalog holds **no human text**. A preset's description and the
  labels of its inputs are locale keys built from its id
  (`settings.mcp.catalog.presets.<id>`), and a test checks that `en` and
  `fr` have them. The brand name is data.
- For a local preset, the settings tell whether its runtime (`npx`, `uvx`)
  is on the `PATH` Kleia starts its servers with. A desktop app often gets a
  shorter `PATH` than a terminal.
- The catalog does **not duplicate a module** of Kleia (files, notes, tasks,
  email, memory, web search). Those go through their own rules and folder
  checks.
- Servers that **only accept an OAuth sign-in** (Slack, Atlassian, Asana,
  remote Notion…) are left out until the MCP client supports the MCP
  authorization flow.

## Consequences

- A preset is added with one token and no knowledge of MCP. "Custom setup"
  opens the full form filled from the preset.
- The catalog changes with Kleia's releases: a new server or version needs
  a new build.
- A preset whose package or address changes upstream breaks until the
  catalog is updated. The pinned version keeps this rare and visible.
