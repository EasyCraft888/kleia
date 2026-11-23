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

With a second factor, the same form asks for it too, and Kleia checks both
at once:

- **Authenticator app**: type the code the app shows now in **Code from the
  authenticator app**.
- **Touch ID** or **Windows Hello**: choose **Unlock with Touch ID** (or
  **Unlock with Windows Hello**), then confirm in the prompt your system
  shows.
- **Use a recovery code**: type one of your recovery codes instead of the
  factor (dashes and case do not matter). Each code works once. If this
  computer no longer offers Touch ID or Windows Hello, a recovery code is
  the way in.

After a wrong passphrase or a wrong second factor, Kleia makes you wait before the next attempt: one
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
  unlocked and the passphrase is deleted, with the second factor and its
  recovery codes.

Every action here, except turning the lock on, asks for the current
passphrase and, when one is set up, the second factor (or a recovery code).

## Second factor

Once a passphrase protects Kleia, you can add one second factor in
**Settings › Lock**. It is optional, and there is only one at a time:

- **Set up an authenticator app** (any TOTP app: on your phone or in a
  password manager). Kleia shows a QR code and the same secret as text:
  scan the code, or type the secret in the app. Kleia draws the QR code
  itself; nothing is sent anywhere. Then type the code the app shows and
  choose **Confirm the code**. Until you confirm, the factor in place stays;
  **Cancel** keeps it.
- **Set up Touch ID** on a Mac, or **Set up Windows Hello** on Windows: your
  system asks you to confirm once, and the factor is set up. Only shown when
  this computer offers it. **Linux offers the authenticator app only.**
- Setting up one factor while the other is in place switches to it: the
  previous one stops working once the new one is confirmed.
- **Remove the second factor**: Kleia then asks for the passphrase alone.

Touch ID or Windows Hello never replace the passphrase: they are asked
after it. On a Mac, adding or removing a fingerprint makes Touch ID
unavailable for Kleia: the prompt no longer satisfies the factor. Unlock
with a recovery code. **Set up Touch ID** is not offered while Touch ID is
the factor in place, so choose **Remove the second factor** first (it asks
for the passphrase and, since the prompt fails, another recovery code), then
**Set up Touch ID** again.

After too many failed fingerprints, macOS locks Touch ID until you type your
Mac account password: until then Kleia sees no Touch ID, and only a recovery
code satisfies the factor.

## Recovery codes

Setting up a second factor shows **ten recovery codes, once**. Save them
somewhere safe outside this computer, then choose **I have saved these
codes**: Kleia will not show them again. Each code unlocks Kleia once in
place of the factor; using the last one does not remove the factor. Setting
up a factor again gives ten new codes, and the old ones stop working.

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
Delete that entry, then restart Kleia: it starts without the lock. It asks
the first question again only if it was never left unlocked; otherwise, turn
the lock on again in **Settings › Lock**. Your data is untouched. The same
applies if you lose both your second factor and your recovery codes: setting
a new passphrase removes the old factor.

## Damaged second factor entry

If the second factor entry in the keychain can no longer be read (service
`Kleia`, name `lock/factor`), Kleia refuses every second factor and every
recovery code, while the unlock form asks for the passphrase alone: the
right passphrase is still refused, and nothing in Kleia gets past it. Delete
that entry in your system's keychain, then unlock with the passphrase alone.
The passphrase still protects Kleia; set up the second factor again in
**Settings › Lock**.
