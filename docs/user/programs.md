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

## Git

The **Git** module runs [`git`](https://git-scm.com) on a repository of
your [allowed folders](files.md), with your own git settings (your name,
your SSH keys, your credential helper).

- **Reads on its own**: the status, the history (`log`), the differences
  (`diff`, `show`), `blame`, the list of branches, and what `clean -n` would
  remove.
- **Asks**: adding files, committing (always with a message: no editor
  opens), checking out a branch, creating a branch, deleting a merged
  branch, and a `reset` that keeps your changes.
- **Asks every time**: pushing, `reset --hard`, `clean -f`, and what
  discards work: checking out files, forcing a checkout, deleting an
  unmerged branch, amending the last commit.
- **Never**: `rebase`, `fetch`, `pull`, `stash`, `switch`, `restore`,
  `tag`, `merge`, `clone`, `remote`, your aliases, git's global options, an
  interactive or `--patch` form, and a forced push.

**Hooks never run**: neither the repository's hooks nor yours, whatever its
settings say. Your pre-commit checks run when you commit in a terminal.

**The repository must be in your allowed folders**: its work tree, its git
folder, the repository a linked work tree shares and the objects it borrows
from. A folder inside an allowed folder whose repository lies above it is
refused, and so is a repository whose git folder holds a symbolic link (or,
on Windows, a junction): git would follow it out of the folder. So is one
whose git folder holds anything but folders and ordinary files (a named
pipe, say). Before your allowed folders have been checked, Kleia reads
nothing of the repository but the `.git` file of its work tree.

**A repository whose index names a path outside it is refused**: git
trusts the list of files in its index (`.git/index`), so an index naming
`../../secret.txt`, an absolute path or a file of the `.git` folder would
have git show or overwrite that file. Kleia reads the index first and
refuses, with the path, one that names a path outside the work tree or in
its git folder, or that it cannot read. The indexes git writes itself pass.

**A repository whose own configuration sets anything unusual is refused**:
a repository's `.git/config` is written by whoever made it, so Kleia runs
git on it only if it holds what `git init` and `git clone` write: the
format and file settings of `core`, the format extensions `git init`
writes, its remotes' addresses and fetch rules (fetching only into that
remote's own `refs/remotes/<remote>/`),
which remote each branch tracks, its submodules' addresses, your name and
email, `init.defaultBranch` and `pull.rebase`. Anything else (an alias, a
filter such as Git LFS's, a diff program, a pager, a proxy, a push setting,
an `include`, a credential helper…) is refused, with the name of the
setting. Move such a setting to your global configuration
(`git config --global`) if you trust it. Your global configuration is
trusted as it is: a repository's `.gitattributes` can still select a filter
you defined there (Git LFS's, for instance), and it runs on the files the
repository says.

**A push goes only to a remote the repository declares** (`origin`, for
instance), never to an address the assistant writes, and the assistant must
name it: a push without a remote is refused. The approval window shows the
remote and the address the repository gives it; your own
`url.….pushInsteadOf` setting, if you have one, may still rewrite it. A
push always checks the server's certificate. Signatures are never
checked: no signature program runs (`%G?` in a log format shows `N`).

**Git only reads a repository that holds another one**: one with
submodules (a `.gitmodules` file), or with another repository inside its
work tree (a folder holding a `.git`, a linked work tree included). Adding,
committing, pushing and every other change are refused there, because git
would run what that other repository's own configuration says; reading
still works, and a submodule's change shows as its commit. A work tree
too large to check (over 200 000 files and folders) is refused for changes
too.

What git prints, commit messages and diffs included, is
[external content](external-content.md).
