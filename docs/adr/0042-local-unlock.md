# 0042 – Local unlock: one owner, a passphrase chosen once, an optional second factor

- Status: accepted
- Date: 2026-11-23

## Context

Kleia reads the owner's notes, tasks, emails and files, and acts on them.
Until now anyone at the keyboard of an unlocked operating-system session
could open the window and do the same. Epic E21 asks the owner of the machine
to unlock Kleia, with an optional second factor.

Kleia has one user, no account and no server. Whatever guards the window
has to be local, has to survive the deletion of `config.yaml`, and must not
be reachable by the model, which drives every tool.

This record was proposed while the epic's branch was open, amended in place
by the later tickets of E21, and accepted in the epic's last commit (E21-7).

## Decision

### Boundary

- **One local owner.** No Kleia account, no second user, no remote login.
- **The lock is a gate on the running app.** While it is locked, the window
  shows the unlock screen and every bound Wails service except the lock
  service fails with `lock.locked`. The gate covers the window only:
  background work already running (indexing, an MCP server, a scheduled
  check) keeps running.
- **What the gate covers** (E21-2): every exported method of every service
  of `wails.Services.Bound()` but the lock service checks the gate first and
  returns `lock.locked` before it reads or writes anything; the attachment
  route `/attachments/` answers 404; `Desktop.Emit`, `EmitData` and
  `AgentSink` drop every event; files dropped on the window are ignored.
  Wails v3.1.0 has no per-call hook, so the check is one line per method,
  held by a test that calls every bound method through Wails' bindings with
  a locked lock and expects exactly `lock.locked`. A method without an error
  return cannot be refused, so every bound method returns one.
- **Background work is not refused.** Every exported method of a bound
  service is callable from the window, so the Go-side ports that used to be
  methods of bound services are now outside them: `wails.ApprovalPort`
  (`ports.Approver`), `wails.QuestionPort` (`ports.Questioner`) and
  `wails.Feed` (`ports.Notifier`, the validations followed, the clicks on
  native notifications). A validation or a question raised while locked
  waits on its context; a notification is kept for the window to read once
  unlocked.
- **No encryption at rest.** Notes, the journal and every other file stay as
  they are. The operating-system account remains the boundary for the disk.
- **No tool for the lock.** No tool is registered for it: the model cannot
  read, set, unlock or disable it. Only the window reaches `ports.Lock`.

### The one-time choice

- With no verifier in the keychain and no remembered choice, the shell asks
  once: set a passphrase, or leave this Kleia unlocked. The question is asked
  on the first launch after the feature exists, existing installs included.
- "Leave unlocked" (`Decline`) is stored in the settings and not asked again:
  `lock: {declined: true}` in `config.yaml` (`ports.Settings.Lock.Declined`),
  written only when true.
- Setting a passphrase stores its verifier in the keychain and locks the app.
  It is accepted from `undecided` and from `open`: a declined lock can still
  be set up.
- **The decision is computed on read**: a verifier means `locked` or
  `unlocked`; without one, the decline means `open`, and nothing means
  `undecided`. `unlocked` is held in memory only, never persisted: a launch
  with a verifier is locked.
- **A verifier present at launch means the app starts locked**, whatever the
  settings say: the settings cannot turn off a lock that exists.
- Disabling the lock (after an unlock) deletes the verifier, the factor and
  the attempt counter, and writes the decline: the app is open and the
  question is not asked again. The decline is written **first**, then
  `lock/factor`, `lock/passphrase` and `lock/attempts` are deleted in that
  order: a crash in between leaves a lock, never secrets without one.

### Passphrase

- At least **8 characters**; shorter fails with
  `lock.passphrase_too_short{min}`.
- Verifier: **Argon2id, 64 MiB of memory, 3 iterations, parallelism 1, a
  16-byte random salt, a 32-byte output**, stored in PHC string form
  (`$argon2id$v=19$m=65536,t=3,p=1$<salt>$<hash>`, salt and hash in
  unpadded standard base64). The implementation uses
  `golang.org/x/crypto/argon2` (dependency approved for E21, imported by
  `internal/domain/lock` only). A check reads the parameters back from the
  string and compares in constant time; a malformed verifier, or one whose
  parameters are out of bounds, is refused as a wrong passphrase.

### Second factor

- **Optional, at most one**, and only once a passphrase exists: TOTP
  (RFC 6238), or the platform authenticator. Off until the owner enrolls one.
- The platform authenticator is **Touch ID on macOS and Windows Hello on
  Windows**. Linux reports none (`Platform = none`) and offers TOTP only;
  enrolling the platform there fails with `lock.factor_unavailable{os,
  method}`. Biometrics never replace the passphrase: they are the second
  step after it. See [Platform authenticator](#platform-authenticator).
- Enrolling either factor shows **ten recovery codes, once**. Each is stored
  only as a hash, works once, and satisfies the second factor whichever it
  is. Using the last one does not remove the factor.
- Enrollment is two calls: `Begin*` (TOTP returns its secret and its
  `otpauth://` URI, shown as a QR code with `qrcode.react`), then `Confirm*`
  with the first code, or the operating-system prompt. The previous factor
  and its recovery codes are destroyed only at `Confirm*`; `LockNow` drops a
  pending enrollment.

### TOTP

- **RFC 6238 on the standard library** (`crypto/hmac`, `crypto/sha1`), no
  dependency: HMAC-SHA1, **6 digits, 30 s steps, one step of clock skew
  either way**. SHA-1 is what every authenticator app computes; HMAC does
  not rely on its collision resistance. The RFC's Appendix B vectors are
  the unit tests.
- The secret is **20 bytes** from `crypto/rand`, given to the app in
  unpadded base32 and as
  `otpauth://totp/Kleia?secret=<secret>&issuer=Kleia&algorithm=SHA1&digits=6&period=30`:
  no user nor host name in the label.
- **A code is never accepted twice**: the last step accepted is held in
  memory, and a code of that step or an older one is refused with
  `lock.factor_wrong`. It is lost on restart, which costs more than a step.
- The clock is injected (`lock.Deps.Now`).

### Recovery codes

- Ten codes of **ten Crockford base32 characters** (50 bits each), shown
  `XXXXX-XXXXX`. Typed input is normalized: uppercase, dashes and spaces
  removed, `O` read as `0`, `I` and `L` read as `1`.
- Each is stored as the **lowercase hex SHA-256 of its normalized form**
  (the ten characters, uppercase, no dash). A KDF would protect nothing
  more: whoever reads the hashes reads the TOTP secret beside them. A typed
  code is compared in constant time with every stored hash.
- A recovery code satisfies **every factor check** (unlock, and the checks
  of every credential change), whichever factor is enrolled. It is removed
  by rewriting the record **before** the check succeeds; if the rewrite
  fails, the check is refused with `settings.keychain_unavailable` (fail
  closed). The list may become empty: the factor stays.
- Re-enrolling issues ten new codes; regenerating them without
  re-enrolling is not offered.

### Platform authenticator

E21-4. `ports.PlatformAuthenticator` (standard library only) is the
operating system's authenticator: `Method(ctx) PlatformMethod`,
`DomainState(ctx) []byte` and `Prompt(ctx, reason) error`, with the
sentinel `ports.ErrPlatformDeclined` for a cancel by the owner, a failed
match or a lockout. `lock.Deps.Platform` holds it; nil means none.

- **Policy per OS.** macOS: Touch ID through LocalAuthentication,
  `LAPolicyDeviceOwnerAuthenticationWithBiometrics`, **biometrics only**,
  no password fallback (`localizedFallbackTitle = ""`). A Mac without
  Touch ID set up reports `none`. Windows: Windows Hello through
  `UserConsentVerifier`, **as Windows offers it, PIN included** (restricting
  it to biometrics would need WinBio, out of scope). Linux: none.
- **Read from the OS every time, never stored.** `State().Platform` and
  every check ask `Method` again. An authenticator that is gone is never
  skipped: the factor stays enrolled and only a recovery code satisfies it.
- **Bound to the finger set (macOS).** The record keeps Touch ID's
  `evaluatedPolicyDomainState`, read right after the confirming prompt. A
  check first compares it with the current one: a change (a finger added
  or removed) makes the factor unavailable until a recovery code unlocks
  and the owner enrolls again. Windows exposes no such state (nil).
- **Enrollment** (`BeginPlatform`, then `ConfirmPlatform(reason)`):
  `BeginPlatform` is refused with `lock.factor_unavailable{os, method:
  platform}` when the method is `none`, then checks the credentials like
  `BeginTOTP`. `ConfirmPlatform` needs one confirmed prompt, then writes
  `{"method":"platform","domain_state":"<base64>","recovery":[…]}` in one
  put, in place of any previous factor (a TOTP secret and its codes are
  destroyed), and returns ten new recovery codes. A declined prompt there
  is `lock.factor_wrong`, not counted, and keeps the enrollment pending.
- **Unlock order**: the backoff, the passphrase, then a recovery code if
  one is given; otherwise, for a platform answer, `lock.factor_unavailable
  {os, method: platform}` when the method is `none` or the finger set
  changed, **not counted** in the backoff and with no prompt shown; then
  the prompt. After a Touch ID lockout (`LAErrorBiometryLockout`, -8, too
  many failed matches), the method reads as `none` until the macOS account
  password resets biometry: until then only a recovery code satisfies the
  factor. A declined prompt is `lock.factor_wrong` and shares the
  backoff; a prompt cancelled by Kleia or the system (a context done,
  `LAErrorAppCancel`, `LAErrorSystemCancel`, an operation cancelled) is
  `cancelled`, not counted. Any other failure of the OS is `internal`.
- **The reason** is the localized text the window passes
  (`FactorAnswer.Reason`, `ConfirmPlatform(reason)`): trimmed, from 1 to
  200 characters of valid UTF-8 with no NUL, `internal` otherwise (an empty
  reason aborts the process on macOS).
- **No mutex during a prompt.** The lock releases its mutex while the
  prompt is shown and takes it back after; any call that takes the mutex
  meanwhile (`LockNow`, a new prompt, `Close` at shutdown, any other call)
  cancels the prompt in flight and voids its answer (`cancelled`). The
  backoff record read before the prompt is therefore still current after
  it.
- **The gate does not ask the OS.** `ports.Lock.Locked()` reports the
  lock without waiting; `wails.LockGate` reads it on every bound call and
  event, never `State`, which asks the OS for the method.
- **Adapters** (`internal/adapters/platformauth`): `prompt_darwin.go`
  (`darwin && cgo`, LocalAuthentication and Foundation, the prompt waits
  on a semaphore off the main queue, `[LAContext invalidate]` when the
  context is done); `prompt_windows.go` (pure Go, go-ole, `CGO_ENABLED=0`:
  `IUserConsentVerifierInterop.RequestVerificationForWindowAsync` with
  Kleia's HWND, on a locked OS thread in the multithreaded apartment,
  `IAsyncInfo.Cancel` when the context is done, `CheckAvailabilityAsync`
  bounded to 2 s); `prompt_other.go` (none, `Prompt` →
  `lock.factor_unavailable`). The mappings of the OS answers are portable
  and tested on every OS. Scenarios use `ports/platformauthtest`, a
  scripted double that never prompts.

### Changing the factor

- `BeginTOTP` (and `BeginPlatform`) takes the passphrase **and the current
  factor**, the first enrollment included: a passer-by at an unlocked
  window cannot enroll their own phone and lock the owner out. A wrong
  answer is `lock.factor_wrong` and counts in the backoff.
- The new secret is held **pending in memory only**, until `ConfirmTOTP`
  accepts one of its codes (one step of skew). A wrong code keeps it
  pending; `ConfirmTOTP` with nothing pending fails with
  `lock.not_enrolled{method: totp}`. The pending enrollment is dropped by
  `LockNow`, a restart, a new `Begin*`, `ClearFactor`, `Disable`,
  `ChangePassphrase` and a successful `ConfirmTOTP`.
- The previous factor is destroyed only when `ConfirmTOTP` writes the new
  record: an abandoned enrollment keeps it.
- `ClearFactor` checks the passphrase and the current factor, then deletes
  `lock/factor`; the passphrase stays.

### Credentials

- **Unlock is one call** taking `LockCredentials{Passphrase, Factor}`: the
  passphrase, then the factor when one is enrolled. There is no half-unlocked
  state. A factor code never stands in for the passphrase.
- **One check** (E21-3): the backoff, then the passphrase, then the factor
  (a TOTP code, a recovery code consumed on success, or a confirmed
  platform prompt), then the backoff record. Unlock and every credential
  change go through it.
- **Every credential change** (`ChangePassphrase`, `Disable`, `ClearFactor`,
  `BeginTOTP`, `BeginPlatform`, the first enrollment included) is made while
  unlocked and takes the same `LockCredentials`: the passphrase and the
  current factor when one is enrolled.
- **Accepted disclosure:** `lock.factor_wrong` after a right passphrase tells
  the person the passphrase was right. The factor stays the barrier and the
  backoff is shared by both steps, so this gives nothing that bypasses it.

### Backoff, no wipe

- A wrong passphrase or a wrong factor delays the next attempt: **1 s, then
  2 s, 4 s, … doubling, capped at 60 s**; a success resets it. An attempt
  inside the delay fails with `lock.backoff{wait_ms}` without being checked.
- The counter is **persisted in the keychain** (`lock/attempts`), so
  restarting Kleia does not reset it. The record is
  `<failures>:<not_before_unix_ms>`, written on each failure and deleted on
  success. The wait is `min(not_before − now, 60 s)`. A record that cannot
  be read is replaced by one at the cap: it delays the next attempt by 60 s,
  once. A record that cannot be written refuses the attempt with
  `settings.keychain_unavailable`. The check and the record are one step,
  under one mutex; the lock never sleeps, it answers `lock.backoff` at once.
- **Nothing is ever wiped** after failed attempts.

### No idle timer

There is no idle or sleep timer. The owner locks from the interface
(`LockNow`). Locking cancels the turn in progress synchronously, through a
canceller the composition root gives the lock: `session.Manager.CancelAll`.
`LockNow` switches the state first, then cancels, then returns. A pending
approval or question ends with the turn's context.

### Storage

- **The keychain holds every lock secret**, under refs read from the
  keychain only, never from the environment (an environment variable would
  let whoever launches Kleia inject a verifier). The store is
  `ports.Keychain` (get, put, delete by ref); `keyring.Keychain` implements
  it on go-keyring alone and refuses every ref outside `lock/`, while the
  provider secrets store (`keyring.Store`, with its environment fallback)
  refuses every `lock/` ref:
  - `lock/passphrase`: the Argon2id verifier (PHC string);
  - `lock/factor`: one JSON record for the second factor, its kind, its
    secret (the TOTP seed) or Touch ID's finger set (the platform; no
    secret, no biometric template) and the hashes of the unused recovery
    codes:
    `{"method":"totp","secret":"<base32>","recovery":["<hex sha256>",…]}`,
    `{"method":"platform","domain_state":"<base64>","recovery":[…]}`
    (`domain_state` omitted on Windows).
    No record means no factor. Every enrollment, switch, use of a recovery
    code and clear is one write of the whole record. A record that does not
    parse accepts no factor answer (fail closed: the owner deletes it by
    hand). Every factor check then refuses, counted as a wrong factor,
    while `State` reports factor `none`: the unlock screen asks for no
    factor, and nothing inside the app gets past it. The way out is to
    delete `lock/factor` in the OS keychain; the passphrase still protects
    Kleia;
  - `lock/attempts`: the backoff counter.
- The settings hold only the decline. A keychain failure is reported with
  `settings.keychain_unavailable`; **a keychain error at launch starts the
  app locked** (fail closed).

### Contract

`ports.Lock` (standard library only), its fake `ports/locktest`, and the
codes `lock.*` of `internal/errcode`:

| Method | Purpose |
| --- | --- |
| `State() LockState` | `{Decision, Factor, Platform}`; the platform authenticator is available when `Platform != none`, read from the OS on each call |
| `Locked() bool` | whether the app is locked, without asking the OS; read by the gate |
| `Decline(ctx)` | leave this Kleia unlocked |
| `SetPassphrase(ctx, p)` | first passphrase, locks the app |
| `Unlock(ctx, creds)` | passphrase and factor, in one call |
| `LockNow(ctx)` | lock, drop a pending enrollment |
| `ChangePassphrase(ctx, cur, next)` | replace the passphrase |
| `Disable(ctx, cur)` | turn the lock off, destroy every secret |
| `BeginTOTP(ctx, cur)` / `ConfirmTOTP(ctx, code)` | enroll TOTP; Confirm returns the recovery codes |
| `BeginPlatform(ctx, cur)` / `ConfirmPlatform(ctx, reason)` | enroll the platform authenticator; `reason` is the localized prompt text |
| `ClearFactor(ctx, cur)` | remove the factor and its recovery codes |

The port has no `Subscribe`: every transition comes from the window, which
rereads `State` after each of its own actions. The interface language while
locked is not part of the port: the Wails lock service exposes it.

**Transition table.** A call outside it fails with its code and changes
nothing.

| Decision | Allowed | Refused |
| --- | --- | --- |
| `undecided`, `open` | `Decline` → `open` (idempotent from `open`); `SetPassphrase` → `locked` | every other mutator: `lock.not_enabled` |
| `locked` | `Unlock` → `unlocked`; `LockNow` → `locked` (no-op) | everything else: `lock.locked` |
| `unlocked` | `LockNow` → `locked`; `Unlock` (no-op); `ChangePassphrase`, `Begin*`, `Confirm*`, `ClearFactor` → `unlocked`; `Disable` → `open` (writes the decline) | `Decline`, `SetPassphrase`: `lock.already_enabled` |

`Confirm*` with nothing pending, and `ClearFactor` with no factor, fail with
`lock.not_enrolled{method}` (`totp`, `platform`, or `none`).

**Codes.**

| Code | Parameters | When |
| --- | --- | --- |
| `lock.passphrase_too_short` | `min` | passphrase under 8 characters |
| `lock.passphrase_wrong` | | wrong passphrase |
| `lock.factor_wrong` | | wrong TOTP, recovery code or platform answer |
| `lock.factor_unavailable` | `os`, `method` | no platform authenticator on this OS, or the enrolled one gone or its finger set changed |
| `lock.locked` | | call refused while locked (the gate, the table) |
| `lock.not_enrolled` | `method` | nothing enrolled or pending for that factor |
| `lock.backoff` | `wait_ms` | attempt inside the delay |
| `lock.not_enabled` | | call that needs a passphrase, before one is set |
| `lock.already_enabled` | | decline or first passphrase while unlocked |

A keychain failure reuses `settings.keychain_unavailable`; a platform prompt
cancelled by Kleia or the system reuses `cancelled`.

## Limits

- The lock stops **a person at the window** of an already unlocked
  operating-system session. It does not stop someone with a shell in that
  session: they can read Kleia's files, and delete the `lock/*` keychain
  items.
- Deleting the verifier returns Kleia to the stored choice (open, or the
  one-time question). There is no fail-closed lockout for a missing
  verifier: it would only lock the owner out of an app whose data stays
  readable anyway.
- An unreadable `lock/factor` record locks the owner out from inside the
  app (see Storage): no factor answer is accepted while the unlock screen
  asks for none. Recovery is manual, by deleting the keychain entry.
- Step-up re-authentication before a sensitive operation is not part of this
  record.
- Touch ID's `evaluatedPolicyDomainState` is deprecated from macOS 15 and
  may change across a major macOS upgrade without any finger changing: the
  factor then reads as changed, and the owner unlocks with a recovery code
  and enrolls again.
- Windows Hello accepts the Windows PIN: on Windows the second factor is
  "something the OS user knows or is", not biometrics only.

## Consequences

- E21-2 implements the passphrase, the keychain store, the backoff and the
  gate; E21-3 TOTP and the recovery codes; E21-4 the platform
  authenticator; E21-5 the unlock screen and the settings. Each builds on
  `ports.Lock` and tests against `ports/locktest`.
- Recovery codes stand in for the second factor, never for the passphrase.
  A forgotten passphrase means deleting the `lock/*` keychain items by hand:
  the data itself is not lost.
- A new bound Wails service is gated by default; only the lock service
  answers while locked.
