# 0077 – Sandboxed Python on WASI

- Status: accepted
- Date: 2026-11-26
- Supplements: [0034](0034-wasm-host-abi.md) (a second wazero runtime,
  apart from the plugins'), [0054](0054-bash-tool-sandbox.md) (the facts
  the journal keeps of a script)

## Context

The model computes badly in its head: a sum over a column, a mean, a date
difference. The bash tool ([ADR 0054](0054-bash-tool-sandbox.md)) can run
a script, but it asks every time, reads most of the disk and has no
sandbox on Windows. A calculation needs none of that: no folder, no
network, no program of the computer. Python's standard library covers
the usual data work (`csv`, `json`, `statistics`, `decimal`,
`fractions`, `datetime`, `re`).

Kleia already runs WebAssembly in process with wazero (`wasmhost`,
[ADR 0034](0034-wasm-host-abi.md)). CPython builds for
`wasm32-wasi` upstream; under WASI preview 1 a guest sees only the
folders it is given and has no outbound socket. Pyodide needs a
JavaScript host and was not considered further.

[ADR 0057](0057-provider-choice-per-capability.md) removed the runtimes
Kleia embedded for transcription, document reading and embeddings: they
were native code to build, sign and supervise on six targets, with
models of gigabytes, for results a hosted service gives better. None of
that holds here: the runtime is one portable WebAssembly module of about
32 MB, the same on every target, run by the Go code Kleia already ships,
with no model and no process to supervise, and nothing a hosted service
would do better for a script that must not leave the machine.

## Decision

**A `python.run` tool.** It takes `{script}` (32 KiB at most) and runs
`python -I -c <script>` in CPython compiled to WASI. It is `ReadOnly` and
`Trusted`: the script is the model's own and reads nothing from outside,
so its output does not taint the conversation, and it changes nothing
outside its run. Its default level is "automatic". The module `python` is
disabled by default and not privileged (it runs no program of the
computer). Its description tells the model to prefer it to bash for
calculations and data processing, that it has no network and the
standard library only.

**A port of its own.** `ports.PythonRuntime.Run(ctx, PythonRun{Script,
Folder, Scratch, MaxOutput}) (PythonResult{ExitCode, Stdout, Stderr,
Truncated, ScratchWritten}, error)`, with `ports.ErrPythonMemoryLimit`.
`ports.WasmSandbox` and `ports.WasmHost` are unchanged. The module knows
only the port; depguard denies wazero to every module and plugin.

**Its own wazero runtime.** `wasmhost.NewPython` builds a runtime of its
own — never the plugins' — with `WithCloseOnContextDone` and without
debug information (wazero would otherwise parse the module's DWARF to
build the stack trace of every stopped call, seconds after the stop), and links
`wasi_snapshot_preview1` alone: no socket extension, no host function of
Kleia. Each call gets:

- arguments `python -I -c <script>` and no environment variable: `-I`
  ignores every `PYTHON*` one, and the build finds its standard library
  from its prefix (`/usr/local`);
- the real wall and monotonic clocks and `crypto/rand` (wazero's defaults
  are fake); `time.sleep` stays wazero's no-op, because a real sleep in a
  host call cannot be interrupted when the call is stopped;
- the standard library mounted read-only at `/usr/local/lib`, served from
  the verified archive in memory, never extracted to disk;
- a private `/tmp` over a fresh folder of the computer, removed after the
  call (`scratchFS`). The folder is opened as a Go `os.Root`, and every
  host call resolves its name inside it: wazero's own `DirFS` joins the
  guest's name to the folder as a string, and on Windows a `\` or a drive
  letter in that name would reach outside. On top of it, `scratchFS`
  refuses a name holding `\` or `:` (defence in depth), symbolic and hard
  links (the host would follow a relative target out of the folder),
  more than 256 MiB written (a gap left by writing past the end of a file
  counts as written), more than 256 files open and more than 10 000
  entries at once. wazero itself refuses a path that climbs out of a
  mount;
- no other folder: an absolute or relative path outside the mounts fails.

**Compiled once, a fresh instance per call.** The module is compiled in
memory the first time a script runs in the process (the composition root
compiles it lazily, the module being off by default), then every call
instantiates it anew: nothing of a call — memory, `/tmp`, interpreter
state — reaches the next. There is no on-disk compilation cache: it
would run native code that was never checked against the pin again.

**Limits.** Two scripts run at once at most, whatever the number of
conversations; a third waits for one to end (or for its own stop), so
that the memory of the scripts stays bounded. 256 MiB of linear memory: a grow past it fails, CPython
raises `MemoryError`, and a script that fails for it ends with
`python.memory_limit {limit: "256"}` (a script that catches the error and
exits normally is a result). 60 s per call (`Spec().Timeout`), and the
user can stop the conversation: both stay the Command's (`tool.timeout`,
`cancelled`), the guest being closed as its context ends. The Command now
gives a timed-out call the code `tool.timeout` itself. 64 KiB kept of each
output (`ports.DefaultMaxOutput`), the result saying when it was cut.

**The files the script wrote are discarded,** and the model is told so in
one line, only when the script wrote any; their content never comes back.

**The journal keeps the script, its exit code and the size of its
output** (`Output.Journal`, the facts of [ADR 0054](0054-bash-tool-sandbox.md)),
never the output.

**The runtime is embedded, pinned by its SHA-256.**
`internal/adapters/wasmhost/pythonrt` embeds the upstream release archive
of the CPython WASI build (`python.wasm` and `lib/`, byte for byte, one
file) and `manifest.json` (`url`, `version`, `size`, `sha256`). The trust
chain: the manifest is reviewed in the repository; `task python:runtime`
(a Go tool, the same on every system) downloads the archive into the
package, keeps it only when its size and SHA-256 match, and does nothing
once it is there; CI fetches it in setup, before any build or test;
`NewPython` checks size and SHA-256 again before reading a byte of it.
The archive is gitignored: a tree where it was never fetched still
compiles, and `python.run` then fails with the runtime missing.

The pinned build is CPython 3.15.2 for WASI SDK 33, from the CPython WASI
build releases (`brettcannon/cpython-wasi-build`).

## Consequences

- A script cannot read a file of the computer, open a socket, or leave a
  file behind; the adapter's tests run the real runtime and prove a path
  outside the mounts and a link out of `/tmp` both fail.
- The binary grows by the archive (about 15 MB). The first script of a
  process pays the compile (a few seconds), then calls start in tens of
  milliseconds; the standard library has no bytecode cache, so an import
  of a large module costs its compile each time.
- Third-party packages, `pip` and C extensions (numpy, pandas) are out:
  the standard library only.
- A work folder for scripts (`python.run_in_folder`, mounted through
  `fsguard`, `SideEffect` and confirmed) is E13-14b's. Mounting a folder
  of the user will need more than `scratchFS`'s link refusal: a folder
  may already hold links pointing out, which the host would follow.

## Follow-up

- **A deviation from the ticket's framing**, which asked for the archive
  to be re-published on Kleia's own release: Kleia has no release hosting
  yet, so the manifest's `url` points at the upstream
  `brettcannon/cpython-wasi-build` release. Its integrity does not depend
  on that host — the size and SHA-256 are pinned in the repository and
  checked on fetch and at load — but its availability does: if upstream
  removes the release, `task python:runtime`, and so CI and every fresh
  build, fail until the manifest points elsewhere. Re-publish the archive
  byte for byte on Kleia's own releases and point the `url` there once
  Kleia has release hosting; the SHA-256 stays the same.
