# 0099 – Programs back: the CLI runner and a deny-by-default bash

- Status: accepted
- Date: 2026-12-05
- Supersedes in part: [0086](0086-refocus.md) (the "Programs" row: the
  allowlisted CLI runner, its `gh` and `pandoc` profiles, the bash tool
  and its sandbox come back)
- Restates: [0053](0053-allowlisted-cli-runner.md) and
  [0054](0054-bash-tool-sandbox.md), both superseded by 0086, with the
  changes below
- Cites: [0005](0005-command-model.md), [0025](0025-tool-warnings-in-the-journal.md),
  [0048](0048-configurable-contamination.md),
  [0070](0070-summary-of-commands-to-confirm.md),
  [0087](0087-code-execution.md), [0098](0098-light-model.md)

## Context

[ADR 0086](0086-refocus.md) removed every program run for the model: the
CLI runner, its profiles and the bash tool. Its argument was cost and
quality: the CLI tools were off by default and carried open security
tickets. [ADR 0087](0087-code-execution.md) brought back model-written
Python, in WebAssembly, for computing; it touches no file outside its
staging and reaches nothing.

That leaves an executive assistant that cannot act on the user's machine:
it cannot list a repository's pull requests, convert a document with the
user's pandoc, or run a pipeline over a folder. MCP servers, which 0086
named as the way back, cover a program only when someone has written a
server for it, and none gives a shell. The summary of a command to
confirm ([ADR 0070](0070-summary-of-commands-to-confirm.md), on the light
model since [ADR 0098](0098-light-model.md)) has no caller without a
command tool.

The 2026-11-26 audit found four defects in what was removed. They were
closed with the removal, not fixed:

- **K-8**: the macOS profile started with `(allow default)`; with the
  network "off", DNS resolved, the Docker socket answered (and
  `docker run -v $HOME:/h --network host` escapes every limit) and launchd
  was reachable.
- **K-2**: `gh` accepts `-R HOST/OWNER/REPO` and URLs; `gh.read` is
  automatic, so it reached any host the model named, even in a tainted
  conversation.
- **K-9**: a PDF from a LaTeX or reStructuredText input, or TeX math in
  Markdown, reached the PDF engine as raw TeX, whose `\input` reads any
  file.
- **K-13**: an MCP server with the id `gh`, `pandoc` or `bash` owned the
  tools of a module that was off, with their automatic default rules.

## Decision

**The runner, its profiles and the bash tool come back as 0053 and 0054
describe them**, with the changes below. Everything else in those records
holds again: an argv array run without a shell, one profile per program,
the argv matched token by token, paths through `fsguard`, one tool per
effect class, output untrusted (source `cli`), the binary located once,
no process outliving its call, `bash.run` confirmed every call, the journal
keeping the script as facts.

**Defaults unchanged.** Every module (`gh`, `pandoc`, `bash`) is off until
the user enables it. `bash.run` is `OnceOnly` and "to confirm", its network
is off, and with no sandbox (Windows, Linux without bubblewrap) it refuses
to run unless the user turns on `unsandboxed`.

### The sandbox denies by default (K-8)

**macOS.** The profile given to `/usr/bin/sandbox-exec` starts with
`(deny default)` and allows only what a shell and ordinary command-line
programs need:

- process fork and exec, signals to its own processes;
- reading files, except Kleia's protected zones and `~/Library/Keychains`;
- writing in the allowed folders, the call's private temporary folder and
  `/dev` (the terminal devices, `/dev/null`);
- reading system settings (`sysctl-read`) and the few mach and IPC services
  the system's own libraries look up at start, listed one by one in the
  profile;
- with the network on, outbound network and DNS.

Network off means no outbound socket, no DNS (the resolver's mach service
is not on the list), and no unix socket outside the private temporary
folder: the Docker socket, launchd's submit and bootstrap, LaunchServices
(`open`), Apple Events (`osascript`) and the preferences daemon
(`defaults write`) are all out of reach.

**Linux.** bubblewrap as in 0054, and also: `/run` and `/var/run` are an
empty tmpfs (the Docker socket, the session bus), and a protected zone that
is a file is hidden by binding `/dev/null` over it.

**Proved by probes.** The adapter's tests run the real sandbox with the
generated profile against probes that must each fail: a DNS lookup, a
connection to the Docker socket, `launchctl submit`, a write in `$HOME`
outside the allowed folders. They run where the sandbox exists (macOS in
CI). If an allowance turns out to be needed that defeats one of them, this
record and the approval window state the real guarantee.

### gh reaches only the GitHub host (K-2)

A repository is `OWNER/REPO`, in `--repo`, `-R` and positionals. A
`HOST/` prefix, or a URL whose host is not `github.com` (or the GitHub
host the module's settings name), is refused with a code before anything
runs. PR and issue URLs are parsed and their repository checked against
the allowlist when one is set. With an allowlist, `gh api repositories/…`
and `gh api graphql` are refused unless they can be tied to an allowed
repository.

### pandoc never hands raw TeX to the PDF engine (K-9)

A PDF output from `--from latex`, `--from rst`, or a `.tex` or `.rst`
input with no `--from`, is refused. From Markdown, `raw_tex`,
`raw_attribute` and TeX math are turned off. The PDF engine runs with
`openin_any=p` and `openout_any=p` in its environment, so TeX itself
refuses to read a file outside the working folder.

### Built-in module ids are reserved (K-13)

An MCP server cannot take the id of a built-in module (`core`, `local`,
`files`, `email`, `gh`, `pandoc`, `bash`, … the whole built-in list,
whether the module is on or off): the configuration refuses it with a code.
Default permission rules apply to built-in commands only, so a server's
tool never inherits an automatic level by its name.

### Retired keys come back

The loader's retired list ([ADR 0086](0086-refocus.md), "Retired
configuration") no longer removes `modules.gh`, `modules.pandoc`,
`modules.bash` or the ignored source `cli`. A configuration written before
E47 loads with them as it did then. One saved after E47 no longer holds
them, so the modules start off, as for a new user.

## Consequences

- The security core again defends a caller that runs programs with the
  user's rights. The confirmation, the sandbox and the profiles are what
  stands between the model and the machine, and each now has the tests
  the audit asked for.
- A shell command can again be summarised before it is confirmed:
  F15-6's last criterion is met by `bash.run`.
- Windows users still get no sandbox: the confirmation is their only
  protection, and the `unsandboxed` setting says so.
- The 0086 rule (one default adapter and one alternative per port) does
  not apply to profiles: a profile is not an adapter of a port but a
  program the user already has. A new profile still needs its scenarios
  and a review of every flag that reads, writes, runs code or reaches the
  network.
