# Programs on your computer

Kleia can run some programs installed on your computer for you, such as the
GitHub CLI. Each one is a module of **Settings › Modules**, off until you
turn it on. Its page says that it runs a program with your rights, and
whether that program is installed.

## What Kleia may run

Kleia never gives the assistant a command line or a shell. For each program
it knows a list of what may run: the subcommands, their options, and what
each one does:

- **reads** (list the pull requests): runs on its own;
- **creates or changes** something (open an issue): asks for your
  approval;
- **removes or closes** something (merge, delete): asks every time, never
  "for this session".

Anything not on the list is refused before the program starts. The approval
window shows the command exactly as it will run, the folder it runs in and
what it does.

The program runs in one of your [allowed folders](files.md), and every file
it is given must be in them. It does not see Kleia's API keys or any other
secret of Kleia's: only the few settings it needs (your language, your home
folder). What it prints is [external content](external-content.md): the
conversation is marked, unless you turn the source "Command-line programs"
off.

When a program is not installed, the assistant says so: install it, then
ask again. Kleia looks for it where your system's package managers put it
(Homebrew, `~/.local/bin`, WinGet…), even when it is not in the `PATH` of
the application.

## Document conversion (pandoc)

The **Document conversion** module runs [pandoc](https://pandoc.org) to
convert a document between Markdown, Word (`.docx`), OpenDocument (`.odt`),
HTML and PDF: ask the assistant to draft a memo and export it to Word, for
instance. Printing the converted text runs on its own; writing the
converted file asks for your approval, and the file must be in your allowed
folders, like the files it reads. A PDF needs a LaTeX installation
(TeX Live, MacTeX or MiKTeX).

pandoc always runs with its `--sandbox` option. Filters, Lua scripts, a
data folder, a defaults file, templates and the PDF engine cannot be chosen.
For a PDF, raw LaTeX in the Markdown is ignored, since it could read any
file of your computer.

## Data queries (DuckDB)

The **Data queries** module runs [DuckDB](https://duckdb.org) so the
assistant can compute over a whole spreadsheet or data file, instead of
reading its first rows: ask it for "the total of the amount column by month
in this spreadsheet", for instance. It reads CSV, Parquet, JSON and Excel
(`.xlsx`) files of your [allowed folders](files.md).

A query only reads, so it runs on its own. The assistant names every file
it reads, and DuckDB may read no other one: not another file of the folder,
nothing outside your allowed folders or in Kleia's own folders, nothing on
the network. Kleia runs DuckDB without a database file and locks it before
the query: one `SELECT`, and nothing that writes a file, opens a database,
changes a setting or installs or loads an extension. To export a result to
a file, ask for it through another tool (a written file, pandoc, or a
[Bash](#bash) script you approve). The result comes back as CSV; past
64 KiB it is cut, and the assistant is told.

Kleia needs DuckDB **1.4.1 or later**; an older one is refused with its
version. Excel files need DuckDB's `excel` extension, which Kleia never
installs itself. Install it once, in a terminal:

```sh
duckdb -c "INSTALL excel"
```

## Bash

The **Bash** module lets the assistant run a bash script it writes, when no
other tool fits. Every script asks for your approval, and the window shows
it whole, with the folder it runs in: read it before approving. No approval
"for this session" covers the next script.

A script runs in a sandbox: on macOS, the system's `sandbox-exec`; on
Linux, [bubblewrap](https://github.com/containers/bubblewrap) (`bwrap`),
which you install from your distribution. In the sandbox it can write only
in your allowed folders and a temporary folder removed afterwards, it sees
neither Kleia's own folders, nor your keychain, nor your SSH folder
(`~/.ssh`; on macOS, nor your git credentials either), and it cannot reach
the network unless you turn on **Let scripts reach the network** in the
module's settings. A script therefore cannot use git over SSH: your keys
stay out of its reach.

Windows has no such sandbox: scripts are refused there, unless you turn on
**Run scripts without a sandbox**. A script then runs with all your rights,
and the approval window says so.

The journal of actions keeps each script, its exit code and the size of
its output.

## GitHub CLI

The **GitHub CLI** module runs [`gh`](https://cli.github.com) as you
signed it in, in a terminal, with `gh auth login`: Kleia never reads or
stores its token. If `gh` is not signed in, the assistant tells you to run
that command.

- **Reads on their own**: pull requests and issues (list, view, diff,
  checks), repositories, releases, workflow runs, labels, searches, and
  `gh api` with `GET`.
- **Asks**: creating or editing an issue or a pull request, commenting,
  reviewing, creating a label, and `gh api` with any other method. The
  approval window shows the method and the path of an API call.
- **Asks every time**: merging or closing a pull request, closing or
  deleting an issue, deleting a release, deleting or archiving a
  repository, `gh api` with `DELETE`.
- **Never**: `gh auth`, `gh secret`, `gh extension`, `gh alias`,
  `gh config`, SSH and GPG keys, codespaces. `gh api` cannot reach another
  address than GitHub's API, read a file into a field, or send headers other
  than `Accept` and `X-GitHub-Api-Version`.

**Allowed repositories**: leave the list empty to let the assistant reach
any repository your sign-in reaches, or list `owner/name` or `owner/*`.
Once the list is set, every call must name its repository, and any other is
refused.
