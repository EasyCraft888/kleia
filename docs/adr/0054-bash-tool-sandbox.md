# 0054 – Bash tool: sandboxing per OS

- Status: superseded by [0086](0086-refocus.md); restated, with changes,
  by [0099](0099-programs-back.md)
- Date: 2026-11-25
- Supplements: [0053](0053-allowlisted-cli-runner.md); amends
  [0025](0025-tool-warnings-in-the-journal.md) in part (facts in the journal)

## Context

The CLI runner ([ADR 0053](0053-allowlisted-cli-runner.md)) never hands the
model a shell: everything it runs is on an allowlist. Some tasks still need
one: a pipeline, a loop over files, a tool no profile covers. A script
cannot be allowlisted, so its safety must come from elsewhere: the user
reads it before it runs, and the system confines what it can touch.

## Decision

**A `bash.run` tool, confirmed every time.** It takes `{script, cwd?}` and
runs `bash --noprofile --norc -c <script>`, found by the locator. It is
`SideEffect`, `Untrusted` (source `cli`) and `OnceOnly`; its default level
is "to confirm". The approval window shows the whole script in the command
view, with its folder, its sandbox and whether it reaches the network. The
module is privileged and disabled by default.

**Confined by the system's sandbox** (`ports.Sandbox`, adapter
`internal/adapters/sandbox`), with one policy (`ports.SandboxPolicy`):

- **macOS**: `/usr/bin/sandbox-exec` (never looked up in `PATH`) with a
  profile written for the call: everything allowed but writing, which is
  allowed only in the allowed folders, the call's private temporary folder
  and `/dev`; Kleia's protected zones and `~/Library/Keychains` neither
  readable nor writable; the security daemon unreachable (no keychain);
  the network denied, local sockets aside. `sandbox-exec` is deprecated by
  Apple but still the system's only sandbox for a command-line program; it
  is what other agents use.
- **Linux**: bubblewrap (`bwrap`, found by the locator): the whole system
  bound read-only, the allowed folders and the temporary folder bound
  writable, the protected zones and `$XDG_RUNTIME_DIR` (the session bus,
  the keyring's socket) covered by an empty tmpfs, every namespace
  unshared (`--unshare-all`, the network too), `--die-with-parent`.
- **Windows**: no sandbox. The tool refuses to run
  (`bash.sandbox_unavailable`) unless the user turns on `unsandboxed` in
  the module's settings, knowingly; the window then says the script runs
  with all the user's rights. The same holds on Linux without bubblewrap.

**Network off by default**, a module setting (`network`) turns it on.

**The working folder** is an allowed folder, checked by `fsguard`. The
environment holds a few variables (home, language, `PATH`, terminal) and
`TMPDIR` set to the private folder, removed after the call: no API key,
no token. Timeout five minutes, each output capped at 64 KiB.

**The journal keeps the script.** `command.Output.Journal` lets a tool
declare facts of a successful call, kept in `ports.JournalEntry.Facts`
(a `facts` column of the journal): `bash.run` keeps the script, its exit
code and the size of its output, never the output. The user approved that
exact text; the journal is where they look for what ran. This amends the
"metadata only" rule of [ADR 0025](0025-tool-warnings-in-the-journal.md)
for facts a tool declares; incognito's audit switch still records nothing.

## Consequences

- A script can read most of the disk (not the protected zones nor the
  keychain on macOS), but writes only where the user allowed and cannot
  send anything out unless the user allowed the network.
- The sandbox is part of the trusted base: the adapter's tests run the
  real one where it exists (macOS in CI, Linux when bubblewrap can run).
- Windows users get no protection beyond the confirmation; the setting says
  so.
