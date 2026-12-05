# 0053 – Allowlisted CLI runner and profile format

- Status: superseded by [0086](0086-refocus.md); restated, with changes,
  by [0099](0099-programs-back.md)
- Date: 2026-11-24
- Supplements: [0003](0003-wasm-plugins.md) (privileged plugins),
  [0005](0005-command-model.md)

## Context

Many things an executive assistant does are already done well by a program
the user has installed: `gh` for GitHub, `pandoc` for documents. Running
them saves writing an integration for each, but a program runs with the
user's rights: it is a privileged plugin in the sense of
[ADR 0003](0003-wasm-plugins.md), and the model must never get a shell.
The classic failures are known: a command line handed to `sh -c` lets
`;`, `|` or `$(…)` run anything; a regular expression over the line misses
a flag smuggled as the value of another (`-o --lua-filter=x`); a `--`
turns a forbidden flag into a positional argument; the program inherits API
keys from the environment.

## Decision

**An argv array, run directly.** A CLI tool takes `{"args": [...], "cwd"}`.
The program is started by `exec` with these arguments, never through a shell
(`ports.ProcessRunner`, adapter `internal/adapters/execrun`): a shell
metacharacter or a newline is a plain character of an argument. On Windows
only an `.exe` is run (a `.cmd` goes through `cmd.exe`).

**A profile per program** (`cli.Profile`, `internal/modules/cli`), written
in Go next to the module, reviewed like code:

- the binary's name; the variables of Kleia's environment passed on, by
  name (nothing else is: no API key, no token); a timeout and an output cap;
- the subcommands allowed (`cli.Command`: its path, `pr list`), each with
  an **effect class**: `read`, `write` or `destructive`;
- per subcommand, the flags allowed (long and short names, with or without a
  value, a closed set of values, a path kind, whether it repeats, and an
  effect that raises the class: pandoc's `--output` writes), how many
  positional arguments, and whether `--` is allowed;
- subcommands forbidden with their own code (`gh auth`);
- a `Refine` hook for what the format cannot say (a repository allowlist
  of the settings, `gh api`'s method), which may raise the class or add
  details for the approval window, never lower it.

**Matched on the parsed argv.** The longest subcommand path the argv starts
with is the command; every following token is a declared flag, its value,
or a positional argument. Refused, with a code and before anything runs:
an unknown subcommand, an undeclared flag (bundled short flags `-abc` and
attached values `-Rx` included), a switch given a value, a value missing or
not in the closed set, a value that starts with `-` given as the next token
(`--flag=-x` says it), a flag repeated that does not repeat, `--` where it is
not allowed, too many positional arguments, a NUL character.

**Paths through fsguard.** The working folder and every path argument are
resolved against the working folder, checked by `fsguard` (read, or write
for an output) and passed absolute; without a `cwd`, the first allowed
folder.

**One tool per effect class.** A profile gives up to three tools:
`<id>.read` (`ReadOnly`), `<id>.write` and `<id>.destructive`
(`SideEffect`, the latter `OnceOnly`). The class therefore reaches the
validation policy through the `Command`, unchanged
([ADR 0005](0005-command-model.md)): by default a read runs on its own, a
write asks, a destructive call asks every time and never for the session.
A call sent to the tool of another class is refused (`cli.wrong_effect`,
naming the right tool). The user can set each tool's level like any other
(`gh.write`, `gh.*`).

**Checked twice.** `Prepare` matches the argv before the approval: an
invalid call never reaches the window, and the window shows the command line
as it will run (`View: "command"`, `Details.command`, `folder`, `effect`).
`Run` matches it again, since the user may have edited the arguments.

**Untrusted output.** Every CLI tool declares `Output: Untrusted`, source
`cli` ([ADR 0048](0048-configurable-contamination.md)): what a program
prints taints the conversation unless the user turns the source off. A
non-zero exit is a result, not a failure: the model reads the exit code and
both outputs, cut at the cap.

**The binary is located once.** `ports.BinaryLocator` looks in `PATH`, then
in the package managers' folders a desktop app's `PATH` lacks
(`/opt/homebrew/bin`, `~/.local/bin`, WinGet links…), and remembers the
absolute path it found. A missing program is `cli.binary_missing` with its
name, which the interface turns into "install it"; it is looked for again on
the next call.

**Coded tool failures.** `command.Result.Error` keeps the `errcode.Error` a
handler wrapped in its failure, and the tool event carries it to the
interface instead of the generic `tool.failed`. The model still reads the
note.

**A privileged built-in module.** Each profile is a built-in module,
disabled until the user enables it. `module.Manifest.Privileged` and
`Programs` let the settings page say that it runs programs with the user's
rights and whether each is installed. Profiles ship with Kleia: there is no
third-party privileged plugin yet; one would declare a profile in the same
format.

**No process outlives its call.** The program runs in its own process group
(a job object on Windows); a cancelled or expired call kills the whole
group, and so does the end of a call.

## Consequences

- Adding a program is a profile and its scenarios, no new security code.
- An allowlist is only as safe as what it lists: a profile's review checks
  every flag that reads or writes a file, runs code (pandoc filters) or
  reaches the network, and declares the paths.
- The model sees more tools (up to three per profile); their descriptions
  list the subcommands of their class.
- A program's own configuration (its login, `~/.config/gh`) is used as the
  user set it up: Kleia neither stores nor reads its tokens.
