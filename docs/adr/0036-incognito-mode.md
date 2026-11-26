# 0036 – Incognito mode: suspending the recording, never the checks

- Status: accepted; superseded in part by
  [0066](0066-local-sources-in-the-index.md) (§ Memory: no memory is saved
  during an incognito conversation)
- Date: 2026-11-22
- Amends: [ADR 0005](0005-command-model.md) (in part)

## Context

E15 lets the user switch Kleia into an incognito mode that leaves no trace.
[ADR 0005](0005-command-model.md) makes every tool call go through
policy → Command → journal, and the journal is written for each call. The
mode needs the recording step to be skippable without weakening the rest.

## Decision

- **Amendment of ADR 0005.** Incognito may suspend the *recording* step of
  policy → Command → journal. It never suspends the policy, the argument
  validation, the approval or the timeout: a tool call is checked and run
  exactly as with incognito off.
- **Three independent switches**, settings `incognito: {audit_log, history,
  logs}` (`ports.IncognitoSettings`). Each means "incognito disables this":
  the audit journal, the persistence of conversations, the application log.
  Each is `true` when the section or the key is missing.
- **Activation lives in memory only** (`internal/domain/incognito`, behind
  `ports.Incognito`). The app always starts with incognito off. Turning it
  on or off is never written to the settings, the database, the journal or a
  log.
- **Switches frozen at activation.** They are read from the settings when
  incognito is turned on and stay unchanged until it is turned off. A new
  activation reads them again.
- **Scope:** the whole application; one control covers it.
- **Toggling mid-way:** a conversation's incognito status is fixed at
  creation. Turning incognito on or off closes the current conversation (an
  incognito one is discarded) and opens a new one. Nothing is persisted
  retroactively.
- **Costs (E7-11):** usage is still recorded, so budgets keep working, with
  no conversation ID.
- **Memory (E9-4):** memory writes behave as usual: they are explicit tool
  calls the user approves.
- **The model cannot read or change incognito:** no tool is registered for
  it. Only the user acts, through the Wails `IncognitoService`.

## Consequences

- Each layer honours its own switch from `ports.Incognito.State()`: E15-2
  (journal), E15-3 (history), E15-4 (logs).
- With incognito on and the audit switch enabled, tool calls leave no
  journal entry: the journal can no longer prove what ran. This is the
  user's explicit choice.
- Nothing relies on the journal for undo or rollback today.
