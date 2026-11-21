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
- An account id matches `^[a-z0-9_]{1,32}$`, is chosen at creation and
  never changes. Kind names follow the same pattern. Lowercase letters,
  digits and `_` keep the id readable in a keychain reference, a YAML key and
  a message id; `-` is left out so that `_` is the only separator.
- A secret field of an account lives in the keychain under
  `module/<id>/accounts/<accountId>/<field>` and never in `config.yaml`.
- A secret field (`"format": "password"`) of an account kind is a
  **top-level property** of the kind's schema, named with lowercase letters
  and digits only (`^[a-z0-9]+$`). A keychain reference is lowercase
  (`ports.SecretRef`), so a capital would build an invalid reference, and
  `keyring.EnvName` uppercases it anyway. `keyring.EnvName` folds `/`, `.`, `-` and `_` into `_` for the
  environment fallback: a nested secret (`x` with `/smtp/password`) or a
  name with a separator (`x` with `smtp_password`) would share
  `KLEIA_SECRET_MODULE_EMAIL_ACCOUNTS_X_SMTP_PASSWORD` with the `password` of
  an account `x_smtp`. With top-level, separator-free names, the last `_`
  of the variable splits the account id from the field unambiguously. A kind
  that breaks the rule is a manifest bug: `module.Resolve` disables the
  module, as for a schema outside the subset.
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
  same rule: top-level, lowercase letters and digits only. A kind that needs
  a second secret (an SMTP password distinct from the IMAP one) names it
  `smtppassword`, not `smtpPassword`, `smtp.password` or `smtp_password`.
