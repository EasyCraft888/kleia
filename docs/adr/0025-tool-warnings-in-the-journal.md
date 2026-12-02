# 0025 – Tool warnings in the journal

- Status: accepted; superseded in part by [0086](0086-refocus.md)
  (the facts 0054 added to the journal)
- Date: 2026-11-22
- Amends: [ADR 0005](0005-command-model.md) (what the journal records)

## Context

The journal ([ADR 0005](0005-command-model.md)) records every tool call:
metadata only, the full content in debug mode alone. Two gaps showed with
the email module.

A call can succeed and still leave something undone: an email sent whose
copy to the Sent folder failed ([ADR 0024](0024-sent-copy.md)). Its outcome
is `success`, rightly, and the journal said nothing more; nobody looking at
it later could tell the copy is missing.

The journal kept the first 200 characters of the arguments (`ArgsDigest`).
For `email.send` that is the recipients, the Bcc and the start of the
subject and body: content, not metadata, kept 90 days.

## Decision

**The journal holds metadata only: warnings as codes, arguments as a
digest.**

- A handler may return `command.Output.Warnings`, codes of the form
  `<module>.<code>` (`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`, e.g.
  `email.sent_copy_failed`). The Command copies them to
  `ports.JournalEntry.Warnings` on a successful call only; anything that is
  not a code is replaced by `command.invalid_warning`. The core does not add
  them to the model's text: the handler's own output tells the model.
- SQLite keeps them in a `warnings` column (additive migration
  `journal_warnings`, comma-joined like the chain); `Entries` reads them
  back.
- `ArgsDigest` is `sha256:` and the hex SHA-256 of the executed arguments in
  canonical JSON (compact, keys sorted), for every tool. Rows written before
  keep their text: no migration.

## Consequences

- The journal tells a success with a warning from a plain success, without
  holding any of the content.
- The journal can tell two calls apart and match a call to known arguments,
  never show them. Seeing the arguments needs the debug mode's `Detail`, as
  before.
- A new warning is a new code, documented by the tool that emits it.
