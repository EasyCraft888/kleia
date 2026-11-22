# Acceptance scenarios

Gherkin scenarios describing the tickets' acceptance criteria. They are run
by `internal/acceptance` with godog: see
[ADR 0007](../docs/adr/0007-strategie-de-tests.md) and the
[contributing guide](../docs/guide/contribuer.md#writing-tests).

New scenarios are written in English (`# language: en`, see
[ADR 0008](../docs/adr/0008-english-repository-language.md)); existing ones
are still in French (`# language: fr`) until epic E14 translates them.

| Folder | Domain |
| --- | --- |
| `securite/` | Command, argument validation, policy, contamination, registry |
| `agent/` | agent loop, event stream, summary |
| `fournisseurs/` | LLM adapters, replayed from `testdata/` |
| `config/` | configuration, secrets, forbidden zones |
| `email/` | email module: IMAP connection security, listing and reading (E10-1); read and search tools over several accounts, through the agent (E10-2); sending through SMTP after the user's approval, once only (E10-3); the Emails panel's inbox and reading view, outside the security core (E10-4); the editable draft in the approval window, revalidated, the account fixed and the edit reported to the model (E10-5); the copy of a sent email saved in the Sent folder, never making the email unsent, and the journal holding a digest of the arguments (E10-11); replies landing in the original's thread, from its account, the original looked up once before the approval and the threading fixed (E10-10); Gmail accounts read and sent through the Gmail API, beside the other accounts, changing nothing, in the original's thread and with no copy saved (E10-7); Outlook accounts read and sent through Microsoft Graph, with immutable ids, changing nothing, an unread-only search telling the model it searched the 100 most recent matches, a reply given as MIME and no copy saved (E10-8) |
| `settings/` | settings screen: email accounts added, edited, tested and removed, passwords in the keychain only, changes applied without a restart, a re-created account not answering to its old references (E10-6); Gmail accounts signed in with Google in the system browser (loopback, PKCE), the address from Google, nothing written before Save, tokens in the keychain only and renewed by themselves (E10-7); Outlook accounts signed in with Microsoft with a client ID alone, on the tenant "common", the address from Microsoft Graph, the rotated refresh token kept (E10-8) |

Each scenario carries the tag of the ticket it checks (`@E2-5`). Tags
excluded by default: `@wip`, `@coffre-systeme`, `@reseau`.
