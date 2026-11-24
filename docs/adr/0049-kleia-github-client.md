# 0049 – Kleia's own GitHub OAuth app for GitHub's MCP server

- Status: accepted (amends 0044 in part)
- Date: 2026-11-24

## Context

GitHub's MCP server (`https://api.githubcopilot.com/mcp/`) signs in with
OAuth but allows no dynamic client registration. Under
[ADR 0044](0044-mcp-oauth-sign-in.md), that left the user two ways in: a
personal access token, or an OAuth app of their own created in GitHub's
developer settings, then its ID and secret typed into Kleia. Both are a
developer's chore, the one [ADR 0041](0041-kleia-google-client.md) removed
for Gmail.

## Decision

- Kleia registers its own **GitHub OAuth App** (callback URL
  `http://127.0.0.1:53134`). The `github` preset signs in with it: the user
  types nothing, and only clicks **Sign in**.
- Its ID and secret are linked into `cmd/assistant` at build time
  (`-ldflags -X main.githubClientID=… -X main.githubClientSecret=…`), from
  `KLEIA_GITHUB_CLIENT_ID` and `KLEIA_GITHUB_CLIENT_SECRET` (`.env` locally,
  the CI's secrets for a release; GitHub Actions forbids secret names that
  start with `GITHUB_`). They are never committed.
- The MCP client takes Kleia's clients by the **exact URL of the server**
  they were made for (`mcpclient.KleiaClients`). A sign-in uses, in order:
  the user's own client (`oauthClientId`), Kleia's client for the server's
  URL, then dynamic registration. A server at any other address, whatever
  its id, never gets Kleia's client: its authorization server comes from its
  own metadata.
- A sign-in with Kleia's client uses the fixed redirect port 53134, like the
  user's own client. The resolved client is kept in the session
  (`mcp/<id>/oauth/client`) so renewing the access needs nothing else; no
  `clientsecret` entry is written for it.
- As for Gmail ([ADR 0042](0042-gmail-kleia-client-only.md)), a build
  without Kleia's GitHub app does not offer the `github` preset
  (`mcp.unknown_preset`). The `github_token` preset (personal access token)
  stays, and the custom server form still accepts a client of the user's.
- The secret of an installed app is not confidential: the sign-in rests on
  PKCE and the loopback redirect, not on it.

## Consequences

- Adding GitHub is one click and one consent, like Notion or Linear.
- A server added with the user's own app before this decision keeps
  signing in with it.
- Revoking Kleia's app in the GitHub account revokes it for that user only;
  an organization that restricts OAuth apps must approve Kleia's.
- A fork builds with an app of its own, or without the preset.
