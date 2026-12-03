# 0087 – Code execution: Python in WebAssembly, a tool that computes

- Status: accepted
- Date: 2026-12-02
- Supersedes in part: [0086](0086-refocus.md) (the "Programs: none" row:
  model-written Python now runs, in the engine this record describes)
- Cites: [0005](0005-command-model.md), [0012](0012-handler-raises-untrusted-mark.md),
  [0021](0021-tool-preparation.md), [0025](0025-tool-warnings-in-the-journal.md),
  [0048](0048-configurable-contamination.md), [0054](0054-bash-tool-sandbox.md),
  [0079](0079-permission-constraints-and-requests.md)

## Context

[ADR 0086](0086-refocus.md) removed every program Kleia ran for the model:
the allowlisted CLI runner, the bash tool and its sandbox
([ADR 0054](0054-bash-tool-sandbox.md)). No code runs for the model today.

Two needs bring code back, in a narrower form:

- **Artifacts (F7).** A presentation, a spreadsheet or a Word document is
  produced and modified by model-written Python (`python-pptx`, `openpyxl`,
  `python-docx`). A Go library fed with structured content was the other
  option; the design session of 2026-12-02 rejected it, because a
  structured format the model fills cannot follow what the model can
  already write in Python.
- **Computing over data.** Totals, group-bys and charts over a CSV or a
  workbook are what the model gets wrong in its head and right in pandas.

The reasons 0086 gave for removing the bash tool were these. Its sandbox
leaked on macOS: with the network "off", DNS, local sockets and Docker got
through (audit K-8). Windows had no sandbox at all. The tool ran the
user's programs, with everything those programs can do. It was off by
default, and carried open security tickets. A tool that cannot run a
command meets none of them, provided its engine gives it no command to
run, no disk and no network on every platform.

The F11-1 spike (#604, comments on #592) ran Pyodide 314.0.8 (CPython
3.14 compiled to WebAssembly) in a sandboxed frame of a Wails 3.1.0
window, on macOS.

## Decision

### The tool: `code.run`

A new module, `code`, adds one tool, `code.run`:

```json
{
  "code": "import pandas as pd\n…",
  "inputs": ["~/Documents/sales.csv"],
  "outputs": ["summary.xlsx"]
}
```

- **`code`**: Python source. What it prints, the value of its last
  expression, and its error (the end of the traceback) come back to the
  model.
- **`inputs`**: files the code needs, by path. Each one is read the way
  `files.read` reads it: within the allowed folders (`fsguard`), bounded
  by a permission rule's `folders` constraint (`code.run` is a `Targeter`,
  [ADR 0079](0079-permission-constraints-and-requests.md)), with the same
  contamination. The code receives copies, under `/in/<name>`, `<name>`
  being the file's base name. Two inputs of the same base name are told
  apart by a suffix, as an artifact's name is: the second
  `data.csv` becomes `/in/data (2).csv`, the next `/in/data (3).csv`, up to
  999 of one name (past it, the call's arguments are refused). The result
  lists each `/in` name with the path it copies.
- **`outputs`**: names of the files the code writes under `/out`. They are
  **not written to disk by `code.run`**. They are staged for the
  conversation and returned to the model as handles
  (`run:<run id>/<name>`, with their size). The model writes one to the
  disk with the files write tool, passing the handle as its content (see
  F11-4). The write is a command of its own: policy, confirmation, the
  journal, the folder constraints, and F7's overwrite guard apply as for
  any write. A file the code leaves in `/out` without naming it is dropped,
  and the result says so. The named outputs of one run weigh at most
  50 MiB together (`code.output_too_large`, see the caps): past it, none is
  staged, and the model is told to write smaller files.
- **The staged budget.** All conversations together keep at most
  **200 MiB** of staged outputs (`memstore.StagedBudget`). When a new
  output would go over it, the oldest outputs, by the time they were
  staged and whatever their conversation, are dropped until it fits.
  Restaging a handle frees its old size, and deleting a conversation frees
  its outputs. A single output over the budget is kept alone, every other
  one dropped (it cannot happen while one run returns at most 50 MiB). A
  dropped handle answers `files.staged_expired {handle}`, distinct from an
  unknown one (`code.staged_not_found`): the write tools write nothing and
  tell the model to run the code again. The store remembers the handles it
  dropped, by name only, until their conversation is deleted.

Reading is folded into `code.run`, and writing is not. A read has no side
effect, and the user's rule for `code.run` already bounds its folders. A
write changes the user's disk, so it gets the approval, the target folder
and the overwrite guard of a write.

**Effects.** `code.run` is `ReadOnly` with a `Trusted` output. It raises the
untrusted mark on a result whose inputs are untrusted (`Output.External`
and `Output.Sources`, [ADR 0012](0012-handler-raises-untrusted-mark.md)).
Its default level is that of `files.read`.

**No nested calls.** The code cannot call Kleia's tools: the "code mode" F8
excludes (#453) stays out, together with the audit finding K-1 it would
meet. Every effect on the user's world is a call the model makes, and the
core sees.

**The journal** keeps, as facts of a successful call
([ADR 0025](0025-tool-warnings-in-the-journal.md)): the SHA-256 of the code
and its size, the input paths, the staged outputs with their size, and the
outcome (`ok`, `error`, `timeout`, `memory`, `output_limit`). It never
keeps the output. The thread keeps the code and its result, like any tool
block.

### The contract every engine honours

The caller cannot tell which engine runs (see below). Whichever runs, it
honours this:

- **No disk.** The code sees an in-memory file system: the standard
  library, the bundled packages, `/in` (copies), `/out`, `/tmp`. No path of
  the machine.
- **No network.** No request, socket, DNS lookup or WebSocket reaches
  anything. Data from the web is fetched by the existing tools and passed
  in as a file.
- **No command.** No process, no shell, no program of the machine.
- **No Kleia.** No binding, no message to Kleia's native channel, no access
  to Kleia's documents.
- **A fixed set of libraries**, bundled with the application, with no
  installation at run time:

  | Kind | Packages |
  | --- | --- |
  | Office | `python-pptx`, `python-docx`, `openpyxl`, `XlsxWriter` (with `lxml`, `et_xmlfile`, `pillow`) |
  | Data | `numpy`, `pandas` |
  | Plots | `matplotlib` (the `Agg` backend) |

  Importing anything else fails with Python's own `ModuleNotFoundError`,
  which the model reads and works around. The list grows by amending this
  record.
- **A fresh interpreter for every run.** Nothing a run leaves behind (a
  global variable, a patched module, a file in `/tmp`) reaches another
  run, and so nothing crosses from a contaminated conversation to a clean
  one. State between runs goes through files. To hide the start cost, the
  next interpreter is started, with its packages imported, while the
  current one is in use.
- **Caps**, each ending the run with an error code the model reads:

  | Cap | Default | Error code |
  | --- | --- | --- |
  | Run time, interpreter start excluded | 120 s | `code.timeout` |
  | Interpreter memory | 1 GiB | `code.memory`, or Python's `MemoryError` caught by the code |
  | Text returned (output, result, error) | 64 KiB | `code.output_limit` |
  | One input file / all inputs | 20 MiB / 50 MiB | `code.input_too_large` |
  | All staged outputs of one run | 50 MiB | `code.output_too_large` |
  | Runs per user message, sub-agents included | 10 | `code.runs_exhausted` |

  Past a cap, the run is **stopped**, not abandoned: the interpreter is
  destroyed before the error is returned (audit K-24). The run limit per
  message is counted for the message and its sub-agents together (audit
  K-25).

### The engine: Pyodide in an isolated frame

The code runs in **Pyodide**, in a **Web Worker** started inside a hidden
**sandboxed frame** of the main window:

- The frame is `sandbox="allow-scripts"`, without `allow-same-origin`. Its
  document is Kleia's own (`srcdoc`) and carries a Content-Security-Policy
  of `default-src 'none'`, with `connect-src 'none'`. Scripts come only
  from that document and from `blob:` URLs, and WebAssembly is allowed.
- The frame fetches nothing. The main document reads the Pyodide runtime
  and the wheels from the application's assets, then hands them to the
  frame in one message. Pyodide's own fetches are answered from memory.
- Files go in and out as bytes in messages, through Pyodide's in-memory
  file system.
- **The time cap is enforced twice.** The frame terminates the worker at
  the deadline. The Go side waits for the frame's acknowledgement, and
  past a short grace period records the stop as unconfirmed.
  `Worker.terminate()` stops a running loop at once (spike). Its price is
  a new interpreter.
- **The memory cap.** Before Pyodide loads, the worker wraps
  `WebAssembly.Memory.prototype.grow`, so that the heap cannot grow past
  the cap. Emscripten turns the refusal into a failed allocation, and
  Python raises `MemoryError`. In the spike, a 1 GiB cap held the heap at
  1,007 MB, and the interpreter stayed usable. Without the cap, Python had
  reached 4 GB and the web process 5.4 GB.

**Hexagonal placement.** A port, `ports.CodeEngine`
(`Run(ctx, CodeRun) (CodeResult, error)`), is used by the `code` module.
Its Wails adapter emits the run to the frontend and waits for the result.
The frontend's `api/` folder returns the result through a bound method
that accepts a result only for a pending run, and only once. Without a
webview (the `server` build tag), there is no engine, and `code.run` is
not registered. Closing the window hides it and never destroys it, so the
engine stays available while Kleia sits in the tray.

**One frame, two epics.** The isolated frame (sandbox attribute, policy,
message relay) is a shared component, used hidden here and visible by the
page viewer of F7 (#594). Whichever ticket comes first builds it in
`frontend/src/shared/`. F11-3 does not wait for F7-2.

**Shipping.** The Pyodide release and the wheels are pinned by version and
SHA-256 in a committed lock file. A build task downloads them, checks
them, and places them in the frontend assets (git-ignored). They are
embedded in the binary like the rest of the frontend. That adds 33 MB to
the application: the interpreter 13 MB, the compiled packages 19 MB
(matplotlib 6.7 MB, pandas 4.0 MB), the pure-Python wheels 1.2 MB.

### Measurements (spike, macOS, Apple M4 Pro)

| What | Result |
| --- | --- |
| Interpreter start / with every package unpacked | 1.8 s / 3.1 s |
| First import of every library | 4.0–4.6 s (pandas 1.5–1.8 s, matplotlib 1.2 s) |
| 30-slide deck with tables, pictures, native charts and notes | 0.65 s, 315 KB; reload, change and save 0.05 s |
| Word document: sections, lists, a table, a picture | 0.11 s |
| 50,000-row workbook with a formula per row and a chart | 3.0 s, 2.2 MB; reload, change one cell and save 10.7 s |
| Group-by over 1,000,000 rows | 63 ms |
| Memory of the web process for the workbook | 1.5 GB peak resident (heap 322 MB) |

The three Office files opened in PowerPoint, Word and Excel for Mac, which
read back their slides, paragraphs and computed formulas.

### Isolation as measured

From the sandboxed frame, with its policy: the parent document, its
storage, `/wails/runtime`, the application's assets, the internet and
WebSocket were all unreachable. From the worker, `fetch`,
`XMLHttpRequest`, `importScripts` and WebSocket were refused. From Python,
`urllib` and sockets failed (`Host is unreachable`), and so did
`subprocess` and `os.system`. No path of the machine was visible, and
`js.fetch` hung until the worker was stopped.

**The policy is the barrier, not the sandbox attribute.** Without
`connect-src 'none'`, the same sandboxed frame called a bound Go method
through a `no-cors` `POST` to `/wails/runtime`: Wails 3.1.0 does not check
the origin of that request in a desktop build. The policy therefore
belongs to the frame document Kleia writes, and is never optional. For
F7's page viewer, where the model writes the page, the policy has to be
imposed from outside the page.

**The native channel.** A message other than a reserved `wails:` one,
posted from the frame to `webkit.messageHandlers.external`, reached
`RawMessageHandler`. Kleia sets no such handler. If it ever does, the
handler checks `IsMainFrame`.

### Fallback

If WebAssembly fails on a platform (Windows or Linux not yet run), the
fallback is an operating-system sandbox for a bundled Python. It honours
the same contract, which a caller cannot tell apart. It reopens audit K-8
and needs a record of its own, per platform. Until then, `code.run`
answers `code.engine_unavailable` on that platform. It never runs the code
anywhere less confined.

### Tests

The core is driven through the port with a double (`codetest`), in Go
Gherkin scenarios. The worker's interpreter side runs under Node with the
same pinned Pyodide files: caps, files in and out, the error codes, and a
`MemoryError` under the cap, so that a Pyodide upgrade that changes how
the heap grows fails a test instead of silently lifting the cap. The
frame's isolation has no automated test, as for F7 (#586): it is checked
at each audit.

## Rejected alternatives

- **A shell, or the user's programs and scripts.** That is what 0086
  removed. It would be argued against 0086 on its own, and MCP servers
  remain the way to bring a program in.
- **An operating-system sandbox first** (`sandbox-exec`, bubblewrap,
  nothing on Windows). The bash tool's macOS profile leaked DNS, local
  sockets and Docker (K-8). Each platform needs its own profile and its own
  review, and Windows has no equivalent. The browser engine's sandbox is
  the same contract on the three platforms, and the most attacked sandbox
  each platform ships.
- **A container behind the toolkit gateway.** The toolkit is optional and
  needs Docker. The user's files would leave the desktop for a server, and
  Office artifacts would stop working offline or without the toolkit.
- **Network access or package installation on request.** Either one turns
  the engine into an exfiltration channel, and installing a package from
  PyPI at run time is a supply-chain risk on every call. The policy's
  `connect-src 'none'` is also simpler to trust when it has no exception.
- **One interpreter kept for the conversation**, like a notebook. It
  starts once, but its state carries injected code from one run to the
  next, and from a tainted turn to a later one. A fresh interpreter,
  prepared in advance, costs memory instead.
- **Code that calls Kleia's tools** ("code mode"). Excluded by F8 (#453).
  A script issuing nested calls would also escape the per-call approval of
  [ADR 0005](0005-command-model.md).
- **`code.run` writing its outputs to disk itself.** One call instead of
  two, but `code.run` would then be a side-effecting tool at every call,
  even for a sum. It would also duplicate the write path, the overwrite
  guard and the record of an artifact's origin.

## Consequences

- The security core gains one read-only tool and no new kind of effect.
  Writes stay with the files tools.
- The application grows by 33 MB, and the first run after launch costs
  about 3 s plus the imports (another 4 s for pandas and matplotlib
  together). The interpreter prepared in advance hides that from the
  second run on.
- The web process holds an idle interpreter (about 130 MB of heap with
  the libraries imported), and up to the 1 GiB cap during a run.
- The files write tool accepts a staged output handle as its content
  (F11-4). Staged outputs live in memory for the conversation, and are
  dropped with it, when Kleia quits, or, the oldest first, past the
  200 MiB all conversations share (F11-6).
- The isolated frame is built once, for this epic and F7.
- **Accepted risks.**
  - Windows and Linux are not verified, and are left for later
    (decision of 2026-12-02). The spike's by-hand check of Wails' native
    channel on Windows (no child-frame gate in 3.1.0) is still owed, as
    for F7's frame.
  - The frame's isolation has no regression test, and a later change that
    loosens its policy fails silently. Bound services sit behind that
    policy alone.
  - The memory cap rests on how Emscripten grows the heap, which the Node
    test guards.
