# 0044 – OAuth sign-in for remote MCP servers

- Status: accepted (amends 0043 in part; amended in part by 0049)
- Date: 2026-11-24

## Context

Many remote MCP servers an executive assistant needs (Notion, Linear,
Atlassian, Monday, Attio, Granola…) accept only an OAuth sign-in, not a
pasted token. [ADR 0043](0043-mcp-catalog.md) left them out of the catalog
until the MCP client supports the MCP authorization flow.

The official Go SDK Kleia uses (`modelcontextprotocol/go-sdk`, ADR 0013)
ships the client side of that flow: `auth.AuthorizationCodeHandler` finds
the authorization server from the protected resource metadata (RFC 9728, or
the server's root for older servers), reads its metadata (RFC 8414),
registers the client (dynamic client registration, RFC 7591) or uses a
given one, and runs the authorization code flow with PKCE and the
`resource` parameter (RFC 8707). The Streamable HTTP transport calls it on
a 401, from inside any request: used as is, a restart in the background
would open a browser.

A probe of 26 well-known servers (2026-11-24) found that most of them allow
dynamic registration; Slack, Asana, Box, HubSpot and GitHub do not.

## Decision

- A remote server declares `auth: oauth` in the settings (`ports.MCPAuthOAuth`)
  and optionally `oauthClientId`, the user's own client. OAuth is refused for
  a local server and beside an `Authorization` header (`mcp.invalid_server`,
  field `auth`).
- **Signing in is an explicit action of the user** (`MCPService.SignIn`),
  never a side effect of a start. It sends one unauthenticated `initialize`
  to draw the server's challenge, then hands it to the SDK's handler. The
  consent page opens in the system browser (https, or http on loopback
  only); the redirect comes back to a loopback listener (`internal/oauthloopback`,
  shared with the email module, ADR 0027), 5-minute timeout, cancellable
  (`CancelSignIn`).
- **Without a client ID, Kleia registers itself** (public client, `none`
  token authentication, its loopback redirect URI, a random port). With one,
  the user's client is used, with its secret from the keychain, on the fixed
  redirect URI `http://127.0.0.1:53134` the user registers on the provider's
  console. A server that allows neither is `mcp.oauth_unsupported`.
- **The session lives in the keychain only**: `mcp/<id>/oauth/client` (the
  resolved client: id, secret, endpoints, scopes) and `mcp/<id>/oauth/token`
  (access token, refresh token, expiry), the user's client secret in
  `mcp/<id>/oauth/clientsecret`. Every new token, a rotated refresh token
  included, is written back. Signing out or removing the server deletes them.
- **A running server never opens a browser.** It sends its session's token,
  refreshed when needed; a missing session, a refused refresh or a 401 puts
  it in the state `sign_in_required` (`mcp.sign_in_required`), without
  retrying with backoff. A sign-in restarts it.
- Failed sign-ins are coded: `mcp.sign_in_denied`, `mcp.sign_in_timeout`,
  `mcp.sign_in_cancelled`, `mcp.oauth_unsupported`, `mcp.sign_in_failed`.
- Client ID Metadata Documents (a client identified by an https URL Kleia
  hosts) are left for later: they need a page Kleia publishes.
- This replaces the last bullet of ADR 0043: the catalog may list servers
  that only accept an OAuth sign-in.

## Consequences

- An OAuth server is added in one step and signed in with one consent; a
  new launch starts it signed in, without a browser.
- Each sign-in without a client ID registers a new client with the server;
  nothing reuses a registration across sign-ins.
- A server that requires an https redirect URI for a client of the user's
  cannot be signed in with one.
- Tests use a fake protected resource and authorization server on loopback
  (`mcpclient/mcpoauthtest`) and a fake browser; never the network outside
  `@network`.
