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
- reading files, except Kleia's protected zones, `~/Library/Keychains` and
  the credential stores below;
- writing in the allowed folders and the call's private temporary folder,
  except the persistence paths below, and in a few devices (`/dev/null`,
  `/dev/zero`, `/dev/random`, `/dev/urandom`, `/dev/tty`,
  `/dev/dtracehelper`, `/dev/fd`), never
  another terminal (`/dev/ttys*`, `/dev/pty*`);
- reading system settings (`sysctl-read`) and the few mach and IPC services
  the system's own libraries look up at start, listed one by one in the
  profile;
- with the network on, outbound network and DNS.

Network off means no outbound socket and no DNS (the resolver's mach
service is not on the list). Whatever the network setting, no unix socket
outside the private temporary folder is reachable: the Docker socket,
launchd's submit and bootstrap, LaunchServices (`open`), Apple Events
(`osascript`) and the preferences daemon (`defaults write`) are out of
reach. Turning the network on adds only outbound IP, the resolver and
certificate trust.

A protected zone cannot be reached by renaming the folder that holds it:
writes (a rename included) are denied on the zone itself and on every
folder above it, up to the allowed folder that contains it.

**Linux.** bubblewrap as in 0054, and also: `/run` and `/var/run` are an
empty tmpfs (the Docker socket, the session bus), and a protected zone that
is a file is hidden by binding `/dev/null` over it. The network namespace
is never shared with the host: sharing it would also share the abstract
unix sockets (X11, some session buses), which a tmpfs does not hide. With
the network on, the script gets its own network through `pasta` or
`slirp4netns`, attached to the sandbox's namespace before the program
starts, with the host's loopback out of reach (so a resolver listening on
it, such as dnsmasq, gives no DNS); with neither installed, a script that
asks for the network is refused (`bash.network_unavailable`).

**Persistence and credentials, denied by default.** The lists live in one
place, `internal/adapters/sandbox/hardening.go`. Inside the allowed
folders, a script cannot write, create or move what runs later outside the
sandbox (`PersistencePaths`, relative to the home folder): the shell's
startup files (`.zshrc`, `.zprofile`, `.zshenv`, `.zlogin`, `.zlogout`,
`.bashrc`, `.bash_profile`, `.bash_login`, `.bash_logout`, `.profile`,
`.config/fish`), the autostart folders (`Library/LaunchAgents`,
`.config/autostart`, `.config/systemd/user`), `.ssh/config`, `.gitconfig`
and `.config/git`. On macOS it cannot write a repository's `.git`, its
`.git/config` or `.git/hooks` either (`GitPattern`, any repository): so
`git init`, `git clone` and `git config` fail in the sandbox, while
`git status`, `commit`, `fetch` and `pull` work. It can neither read nor
write the credential stores (`CredentialPaths`): `Library/Keychains`,
`.ssh`, `.aws`, `.netrc`, `.config/gh`, `.docker/config.json`, `.kube`,
`.gnupg`, `.local/share/keyrings`, `.password-store`, and the browsers'
cookies and profiles. The rename rule of the protected zones covers these
paths too.

On Linux, bubblewrap mounts and cannot match a pattern: the persistence
paths and credential stores that exist when the call starts are bound
read-only or hidden, but one that does not exist yet can be created in an
allowed folder that holds it, and `GitPattern` is not enforced.

**No process outlives its call.** On macOS a script can detach a process
(`setsid`) from its group; the runner follows every fork of the script and
kills all of them when the call ends, normally, on cancellation or on
timeout. A process belongs to the call when its parent's unique id is
known or it stays in the call's group or session; the tree is scanned on
each fork and every 100 ms, then stopped and killed at the end. One race
remains: a process that forks and exits between two scans, whose child
has already called `setsid`, cannot be tied back to the call (only
Endpoint Security, which needs an entitlement, could). On Linux, bubblewrap's own process namespace and
`--die-with-parent` do it.

**What the sandbox does not hide.** A script reads the rest of the disk:
the user's documents and anything not listed above. On macOS,
`launchctl print` still lists the user's services, through the bootstrap
port no profile rule controls; it is information, with no effect. On
Linux, keychains other than the listed ones are not hidden.

**Proved by probes.** The adapter's tests run the real sandbox with the
generated profile against probes that must each fail: a DNS lookup, a
connection to the Docker socket, `launchctl submit`, a write in `$HOME`
outside the allowed folders, a renamed parent of a protected zone, another
terminal, a git hook, a shell startup file, a credential store and a
detached process. They run where the sandbox exists (macOS in
CI). If an allowance turns out to be needed that defeats one of them, this
record and the approval window state the real guarantee.

### gh reaches only the GitHub host (K-2)

A repository is `OWNER/REPO`, in `--repo`, `-R` and positionals. A
`HOST/` prefix, or a URL whose host is not `github.com` (or the GitHub
host the module's settings name), is refused with a code before anything
runs. PR and issue URLs are parsed and their repository checked against
the allowlist when one is set. With an allowlist, `gh api repositories/…`
and `gh api graphql` are refused unless they can be tied to an allowed
repository, and searches are bound too: a `repo:`, `org:` or `user:`
qualifier, an `--owner` or the owner of `repo list` outside the list is
refused, and an issue or pull request search must be scoped to the
list. Only the names of repositories outside the list can still show up,
through `search repos` or a bare `repo list`. gh gets `GH_HOST` from the settings for each call, never from
Kleia's environment. A `gh api` GraphQL call is classed by its query,
whatever its method: a mutation is a write. The approval window shows the
method and the path of an API call.

### pandoc never hands raw TeX to the PDF engine (K-9)

A PDF output from LaTeX, reStructuredText or HTML (whose math spans are
TeX the LaTeX writer emits verbatim), named by `--from` or picked from an
input's extension, is refused (`pandoc.pdf_from_tex`). Any other input but
Word or OpenDocument is read with a Markdown reader that has `raw_tex`,
`raw_attribute`, TeX math and `latex_macros` turned off. For a PDF, a
metadata or variable value holding a backslash or a caret (TeX's `^^5c`
is a backslash) is refused. `--extract-media` is allowed only when every
input is Word, OpenDocument or EPUB, since older pandoc versions write
outside the folder from a crafted `data:` image. The PDF engine runs with
`openin_any=p` and `openout_any=p` in its environment, so TeX itself
refuses to read a file outside the working folder (MiKTeX, on Windows,
ignores them: there the reader and value rules are the guard).

### Built-in module ids are reserved (K-13)

An MCP server cannot take the id of a built-in module (`core`, `local`,
`files`, `email`, `gh`, `pandoc`, `bash`, … every prefix of a built-in
tool, whether its module is on or off). Adding one in the settings is
refused (`mcp.reserved_id`). A server already in the configuration under a
reserved id (added before the ids were reserved) is kept as written but
never started: Settings › MCP servers shows why, and a notice at each
launch asks the user to rename it until they do. Nothing is deleted, its
secrets included. Reservation is decided on the decoded
configuration, so a YAML alias or merge key does not get around it.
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
