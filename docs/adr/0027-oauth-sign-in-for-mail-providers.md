# 0027 – OAuth 2.0 sign-in for mail providers

- Status: accepted
- Date: 2026-11-22

## Context

Gmail (E10-7) and Outlook (E10-8) accounts sign in with OAuth 2.0. The user
brings their own client ID (and Google client secret) from their own
console (human decision, 2026-11-22); Kleia ships none. Modules cannot
import adapters (depguard), `ports.Secrets` is read-only, and Microsoft
rotates refresh tokens.

## Decision

- `internal/modules/email/oauth`, on `golang.org/x/oauth2` (root package
  only, endpoints written by hand), is shared by the Gmail and Outlook
  adapters.
- Sign-in: system browser (opener injected by the composition root),
  loopback redirect on `127.0.0.1` (and `::1` for `localhost`) on a random
  port, root path, PKCE S256, random state, first matching request only,
  5-minute timeout, cancellable. The callback page carries no text.
- The refresh token is a secret field `refreshtoken` of the account kind
  ([ADR 0019](0019-module-accounts.md)): keychain only, removed with the
  account. Access tokens and granted scopes stay in memory, keyed by the
  refresh token's digest.
- Refresh is automatic, serialized per account; a rotated refresh token is
  written back to the same keychain reference, through a local `Store`
  interface (`Get`/`Set`) satisfied by the keychain adapter. Nothing else is
  written by the module.
- `invalid_grant`/`invalid_client` → authentication failed; network →
  unreachable; tokens are never deleted on failure. No revocation in V0; no
  XOAUTH2 over IMAP.

## Consequences

- A module writes the keychain at runtime, under its own account's
  reference.
- The redirect URI the user registers is part of the user guide and hard to
  change.
- Tests use a fake authorization server on loopback and a fake opener that
  follows the redirect; never the network outside `@network`.
