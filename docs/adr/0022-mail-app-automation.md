# 0022 – Installed mail apps through their automation interface

- Status: accepted
- Date: 2026-11-22

## Context

E10-9 reads and sends through the mail app installed on the machine. Its
automation runs another language (JXA, PowerShell/COM) and the OS guards it
with a permission prompt.

## Decision

- `email/mailapp` talks to the app through one `Bridge` port that runs a
  closed set of scripts embedded in the binary; arguments and results are
  JSON data, never script text. No eval, no templated script.
- Apple Mail (macOS, JXA via `osascript`) and classic Outlook (Windows, COM
  via PowerShell). No Outlook for Mac, no new Outlook, nothing on Linux.
- Kinds are offered by run-time detection of the OS and the app, which
  never sends an Apple event; the permission prompt only follows the
  user's "Connect" click. A refused permission is its own error code.
- One Kleia account is one app account, stored by its stable id.
- Search scans the most recent 500 messages; the model is told. A reply
  needs the original in the app; the app files sent mail itself.

## Consequences

- CI only runs a fake bridge; the real scripts are checked by hand.
- Message ids are the app's: moving a message in the app may break its ref.
