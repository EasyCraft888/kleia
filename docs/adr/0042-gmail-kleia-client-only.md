# 0042 – Gmail signs in with Kleia's client only

- Status: accepted (amends 0041 in part)
- Date: 2026-11-24

## Context

[ADR 0041](0041-kleia-google-client.md) made Kleia's own Google client the
default and kept, as an option, a client of the user's own (a client ID
and secret typed in the account's form). That option brings two fields
nobody needs into the form and a `clientsecret` that only some accounts
have. The settings require every secret field of a kind for the
connection test, so an account on Kleia's client failed its test with
`/clientsecret required`.

## Decision

- A Gmail account always signs in, and renews its access, with Kleia's
  own client. Its kind's schema has the address and the refresh token
  only: no `clientId`, no `clientsecret`.
- A build without Kleia's client (no `GOOGLE_CLIENT_ID`) does not offer
  the Gmail kind for a new account. This uses the kind-availability hook of
  [ADR 0029](0029-mail-app-automation.md).
- `email.OAuthAccount` loses its `ClientSecret`. An account's own client
  ID stays for Outlook, a public client.
- Outlook is unchanged: its client ID stays the user's own.

## Consequences

- An organization that only allows its own OAuth apps cannot use Gmail
  through the Gmail API. It can still read its mail through IMAP or a mail
  app.
- An account saved with a `clientId` by an earlier development build no
  longer matches its schema. It has to be removed and added again; its
  refresh token belonged to another client anyway.
