# 0041 – Kleia's own Google OAuth client

- Status: accepted (amends 0027 in part)
- Date: 2026-11-23

## Context

[ADR 0027](0027-oauth-sign-in-for-mail-providers.md) has the user bring
their own OAuth client: a Google Cloud project, the Gmail API enabled, a
consent screen published, a "Desktop app" client, then its ID and secret
pasted into Kleia. That is ten minutes in a developer console before the
first email, and it loses most users before they start. The sign-in itself
(system browser, loopback redirect, PKCE) is already as simple as Google
allows.

## Decision

- Kleia ships its own Google OAuth client, of the "Desktop app" type. A
  Gmail account that names no client signs in, and renews its access, with
  it: the user only clicks **Sign in with Google**.
- The client ID and secret are linked into `cmd/assistant` at build time
  (`-ldflags -X main.googleClientID=… -X main.googleClientSecret=…`), from
  `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`: `.env` locally (gitignored,
  read by `Taskfile.yml`), the CI's secrets for a release. They are never
  committed, so a fork builds with a client of its own, or none.
- Google treats the secret of an installed app as public: the sign-in rests
  on PKCE and the loopback redirect, not on it. It is still kept out of
  the repository, as Google asks.
- `oauth.Provider` carries the default client (`Provider.Default`); an
  account's own client, when it names one, wins. Kleia's own client has no
  keychain entry: `clientsecret` is stored only with a client ID of the
  user's.
- The `clientId` field of a gmail account becomes optional and comes after
  the sign-in in its form. A build without Kleia's client refuses a sign-in
  with no client ID as a missing `clientId` field, before any browser opens.
- Outlook is unchanged: its client ID stays the user's own.

## Consequences

- Gmail's reading scope (`gmail.readonly`) is *restricted*: until Google has
  verified the app, the consent page warns that the app is unverified and
  the client serves at most 100 users. Lifting that takes Google's
  verification (domain, privacy policy, demo video) and a yearly CASA
  security assessment.
- A refresh token belongs to the client that obtained it: moving an account
  from Kleia's client to one's own, or back, means signing in again.
- Revoking the access from the Google account revokes Kleia's client for
  that user only.
