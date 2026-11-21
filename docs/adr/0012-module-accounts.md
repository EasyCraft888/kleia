# 0012 – Module accounts

- Status: accepted
- Date: 2026-11-21

## Context

V0 supports several email accounts at once, across providers (IMAP, Gmail,
Outlook, the installed mail app). A module configuration is one object
validated against `Manifest.ConfigSchema` within the
[ADR 0009](0009-generated-forms-json-schema.md) subset. That subset has no
arrays of objects, and secret refs are derived from JSON pointers.

## Decision

A module may declare **account kinds**: `Manifest.AccountKinds` maps a kind
(`imap_smtp`) to a JSON Schema in the ADR 0009 subset, which SchemaForm
renders for one account.

- Accounts are stored in `modules.<id>.accounts.<accountId>` as
  `{kind, config}`, next to `modules.<id>.config`.
- An account id matches `^[a-z0-9_]{1,32}$` (no `-`, because
  `keyring.EnvName` maps `-` and `_` alike), is chosen at creation and never
  changes. Kind names follow the same pattern.
- A secret field of an account lives in the keychain under
  `module/<id>/accounts/<accountId>/<field>` and never in `config.yaml`.
- `module.Resolve` validates each account against its kind; an invalid or
  unknown-kind account is disabled on its own, and the module stays enabled.
- Tools expose a message as `<accountId>:<MessageID>`; the part after the
  first `:` is the provider's opaque MessageID, never parsed by the tools.

## Consequences

- No index-based secret refs: reordering or removing an account orphans
  nothing.
- Renaming an account means delete + create: ids appear in conversation
  history.
- A kind with no password (OAuth) declares its own secret fields under the
  same rule.
