# 0028 – Connecting an account in the settings

- Status: accepted
- Date: 2026-11-22

## Context

Some account kinds cannot be filled by typing: OAuth kinds get a token and
the address from the provider (E10-7/8), mail-app kinds pick an account the
app reports (E10-9). The form is generated
([ADR 0009](0009-generated-forms-json-schema.md)) and secrets reach the
keychain before `config.yaml` (E10-6).

## Decision

- A module may provide a `module.AccountConnector`; the settings call it
  from a "connect" step and get identities: an address, a config patch
  (fields shown read-only) and secrets (never sent to the interface).
- The step is placed by the presentation hint `"ui:widget": "connect"` on
  the kind's identity field; token fields use `"ui:widget": "hidden"`.
  `SchemaForm` accepts extra widgets from the feature that renders it.
- Secrets of a connection stay in memory, per form, until Save writes them,
  keychain first; they are dropped on cancel, on a new connection or after
  10 minutes.
- Saving a connectable kind requires its config to equal a pending
  connection's, or the stored one unchanged with its secret present;
  otherwise `settings.sign_in_required`, nothing written.

## Consequences

- Nothing is written before Save; deleting an account removes its tokens.
- Changing a credential of a connected account means connecting again.
