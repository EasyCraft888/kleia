# 0076 – Known programs in core tools

- Status: accepted
- Date: 2026-11-26
- Supplements: [0053](0053-allowlisted-cli-runner.md) (the CLI runner),
  [0057](0057-provider-choice-per-capability.md) (the system ffmpeg)

## Context

[ADR 0053](0053-allowlisted-cli-runner.md) runs the programs the user has
installed as tools of their own, each through a profile the user enables,
its output untrusted. [ADR 0057](0057-provider-choice-per-capability.md)
already lets the transcription use a system ffmpeg, found through
`ports.BinaryLocator`, when it is there. Some core tools would gain the
same way from a well-known program without exposing it to the model:
`files.search` walks the allowed folders in Go and reads every file, which
is slow over a large folder, while ripgrep does the same work several
times faster (E13-9).

Such a program is not a CLI tool: the model never chooses it, never sees
its command line and never reads its raw output. Running it must not
change what the tool returns, nor weaken the guard of the files module
(`internal/fsguard`), nor need a setting.

## Decision

**A core tool may run a known program, automatically, when it is
installed.** No setting, no profile, no opt-in: the program is found
through `ports.BinaryLocator` and run through `ports.ProcessRunner`, the
locator and the runner the composition root already builds for the CLI
runner. The first such program is ripgrep (`rg`) in `files.search`.

**Under these conditions, all of them:**

- **Kleia fixes the program and its flags.** The command line is built by
  the tool, never by the model. Model text goes only into an attached value
  (`--regexp=<text>`, `--glob=<pattern>`) or after `--`, so it can never be
  read as a flag. Flags that run another program or leave the guarded tree
  are never passed (for rg: no `--pre`, no `--search-zip`, no `--follow`).
- **No configuration of the user's is read** (`--no-config`), and the
  environment is minimal: `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, the
  temporary folder variables, `LANG`, `LC_ALL`; never a variable that
  points the program at a configuration (`RIPGREP_CONFIG_PATH`).
- **Every path the program reports is checked again** by the guard, as if
  the tool had found it itself; the protected zones are also excluded from
  the program's own walk, so their content is never read.
- **The output is parsed and never passed on raw**: the tool keeps only
  the complete records it understands (a cut last line is dropped) and
  builds its usual result from them. The result keeps the tool's trust
  level and marks (`files.search` stays trusted, with the per-file
  downloaded mark), not the CLI runner's untrusted output.
- **A pure-Go fallback gives the same result.** When the program is
  missing or cannot start, or fails without answering, the tool's own Go
  code runs, silently. The contract (fields, text, limits) is the same
  either way.
- **The run is bounded**: a timeout, after which the tool reports that the
  search stopped (no fallback: the walker would be slower still), and a cap
  on the output kept. When the tool needs only the beginning of the output,
  the program is stopped at the cap (`ports.ProcessRequest.StopAtCap`): the
  runner kills it and its process group as soon as its standard output
  goes past the cap, and returns what it read, marked `Stopped` and
  `Truncated`, with no error.

**For ripgrep in `files.search`:** rg's answer is used when it exits 0
(found) or 1 (nothing found), and when it exits 2 with at least one
parsed record: exit 2 means an error on some file (an unreadable file, a
folder that vanished), and the records are a partial answer, as the walker
skips an unreadable file. The walker runs instead when rg is missing
(`ports.ErrBinaryMissing`), cannot start (`ports.ErrProcessStart`), exits
with another code, or exits 2 with no record. A run stopped or cut at the
cap is an answer, whatever its exit code, only when it holds the limit
(see below). The timeout is 30 s per folder searched. A file listing is
read NUL-separated (`--files -0`), so a name holding a newline stays
whole.

rg has no global limit: it keeps searching every file once it has more
results than the search keeps, and without a stop the walker, which stops
at the limit, was thousands of times faster on a common word (2 ms against
about 10 s on 100,000 files). So the output cap follows the limit: `limit`
× 5 matches × 4 KiB for a content search, `limit` × 4 KiB for a name glob,
the whole 4 MiB for a listing without a glob, never more than 4 MiB; rg is
stopped at the cap and a cut last record is dropped. When the results kept
reach the limit, the search reports the limit reached. When fewer are kept,
the cut may have dropped results the walker keeps (a line longer than the
cap, records of files the guard rejects filling it, a listing without a
glob past 4 MiB): the walker runs instead, over every folder, without a
second run of rg. Over several folders, one stopped at the limit ends the
search; one stopped short of it hands the whole search to the walker.
Measured again with the stop, a common word takes 41 ms
for 50 results and 8 ms for 5 (the walker: 2 ms and under 1 ms), against
3.4 s for rg and 5.5 s for the walker on a rare word.

The name filter is passed as a case-insensitive `--glob` written
with character classes, not `--iglob`: rg gives `--iglob` precedence over
every `--glob`, which would let a zone whose name matches back into the
walk.

## Consequences

- A user who installs ripgrep gets a faster search with nothing to
  configure; one who does not sees no difference but the speed.
- rg does not list symbolic links to files (no `--follow`) where the
  walker keeps those whose target passes the guard: a link to a file is
  found by the walker only. rg searches files in parallel, so the order
  of its results is not deterministic: once the limit is reached, the
  results kept may differ from one search to the next, and from the
  walker's.
- Each new known program needs its own fixed command line, re-guarding,
  parser and fallback, reviewed against this list; a program the model
  should drive stays a CLI profile ([ADR 0053](0053-allowlisted-cli-runner.md)).
- Kleia does not ship ripgrep: it is used only when the user installed it.
