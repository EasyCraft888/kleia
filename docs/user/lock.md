# Lock

The lock asks for a passphrase before Kleia shows anything. It protects
Kleia from a person at the keyboard of your computer while your session is
open. There is no Kleia account and no server: the passphrase only exists on
this computer.

## The first question

The first time Kleia starts with the lock, it asks once:

- **Set a passphrase**: type it twice (at least 8 characters). Kleia then
  locks, and asks for it at every start.
- **Leave Kleia unlocked**: Kleia remembers the choice and does not ask
  again. You can turn the lock on later in the settings.

Nothing else of Kleia is shown until you answer.

## Unlock Kleia

While Kleia is locked, the window shows the passphrase form and nothing
else: no conversation, no panel, no settings. Type the passphrase and choose
**Unlock**.

After a wrong passphrase, Kleia makes you wait before the next attempt: one
second, then twice as long after each new mistake, up to one minute. The
form shows the wait and **Unlock** stays unavailable until it has elapsed.
The wait also applies after a restart of Kleia. A right passphrase resets
it. Nothing is ever deleted after wrong attempts.

## Lock now

When a passphrase protects Kleia, **Lock Kleia**, at the bottom of the
sidebar next to **Settings**, locks it at once. The answer being written
stops, and the unlock form replaces the window. There is no automatic lock
after a time without use.

## Manage the lock

In **Settings › Lock**:

- **Turn the lock on**, when Kleia was left unlocked: type a new passphrase
  twice. Kleia locks at once.
- **Change the passphrase**: type the current one, then the new one twice.
- **Turn the lock off**: type the current passphrase. Kleia then starts
  unlocked and the passphrase is deleted.

A second factor (an authenticator code, Touch ID or Windows Hello) is
optional and comes in a later version. Linux will offer the authenticator
code only.

## What the lock does not do

- It does not encrypt anything. Your notes, conversations, journal and
  settings stay as they are on the disk: anyone who can read your files can
  read Kleia's. Your computer's account remains what protects the disk.
- It does not stop someone who can run programs in your session.
- Work already running in the background keeps running while Kleia is
  locked (indexing, an MCP server, a scheduled check); only the window and its
  actions are blocked.

## Forgotten passphrase

Kleia cannot recover it. The passphrase is stored, as a hash only, in your
system's keychain (Keychain on macOS, Credential Manager on Windows, Secret
Service on Linux), under the service `Kleia` and the name `lock/passphrase`.
Delete that entry, then restart Kleia: it asks the first question again.
Your data is untouched.
