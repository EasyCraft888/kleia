# Programs on your computer

Kleia can run some programs installed on your computer for you: the GitHub
CLI, pandoc to convert documents, and bash scripts. Each one is a module of
**Settings › Modules**, off until you turn it on. Its page says that it runs
programs with your rights, and whether each program it needs is installed.

## What Kleia may run

For the GitHub CLI and pandoc, Kleia never gives the assistant a command
line or a shell. For each program it knows a list of what may run: the
subcommands, their options, and what each one does:

- **reads** (list the pull requests): runs on its own;
- **creates or changes** something (open an issue): asks for your
  approval;
- **removes or closes** something (merge, delete): asks every time, never
  "for this session".

Anything not on the list is refused before the program starts. The
arguments go to the program as they are, never through a shell: a `;` or a
`|` is only a character. The approval window shows the command exactly as
it will run, the folder it runs in and what it does. If you turned on
**Summarize the commands to confirm** in **Settings › Light model**, the
light model also writes a short summary of it (see
[The summary of a script](validation.md#the-summary-of-a-script)).

The program runs in one of your [allowed folders](files.md), and every file
it is given must be in them. It does not see Kleia's API keys or any other
secret of Kleia's: only the few variables it needs (your language, your home
folder, its own settings folder). A program that runs too long is stopped,
and a very long output is cut; the assistant is told so.

What a program prints is [external content](external-content.md): the
conversation is marked, unless you turn the source **Command-line programs**
off in **Settings › Contamination** (see
[Choosing what counts as external content](external-content.md#choosing-what-counts-as-external-content)).

When a program is not installed, the assistant says so: install it, then
ask again. Kleia looks for it where your system's package managers put it
(Homebrew, `~/.local/bin`, WinGet, Scoop…), even when it is not in the
`PATH` of the application.

## Document conversion (pandoc)

The **pandoc** module runs [pandoc](https://pandoc.org) to convert a
document between Markdown, Word (`.docx`), OpenDocument (`.odt`), HTML and
PDF: ask the assistant to draft a memo and export it to Word, for instance.
Printing the converted text runs on its own; writing the converted file
asks for your approval, and the file must be in your allowed folders, like
the files it reads. A PDF needs a LaTeX installation (TeX Live, MacTeX or
MiKTeX).

pandoc always runs with its `--sandbox` option, so it reads and writes only
the files on the command line. Filters, Lua scripts, a data folder, a
defaults file, a header to include, templates and the PDF engine cannot be
chosen. A reference document that gives a Word file its styles can, when it
is in your allowed folders. The images of a document are extracted to a
folder only from a Word, OpenDocument or EPUB file.

A PDF is made by LaTeX, which could read any file of your computer that the
document names. So:

- a PDF is never made from LaTeX, reStructuredText or HTML: convert the
  document to Markdown or Word first;
- from Markdown, raw LaTeX and TeX math are not passed on: they are read as
  plain text;
- a title or another value given for the PDF cannot hold a backslash or a
  `^` (LaTeX reads `^^5c` as a backslash);
- LaTeX itself reads and writes only in the folder the conversion runs in.

A PDF from Word or OpenDocument is made as usual.

## Bash

The **Bash** module lets the assistant run a bash script it writes, when no
other tool fits. It is off until you turn it on, and every script asks for
your approval: the window shows it whole, with the folder it runs in, its
sandbox and whether it reaches the network. A character that would not
show, or would reorder the text around it (a bidi control, a zero-width
space), is written as its code, such as `\u{202E}`, and highlighted, so
what you read is what runs. Read it before approving. Only
"Yes, this time" covers a script: no approval "for this session" covers the
next one.

The script runs in one of your allowed folders, with a few variables of
Kleia's (your home folder, your user name, your language, `PATH`, the
terminal, the shell, the time zone): no API key, no token. It is stopped
after five minutes, and each of its outputs is cut at 64 KiB.

The [audit journal](validation.md#what-the-journal-keeps) keeps each
script, its exit code and the size of its output, never the output itself.

### The sandbox

A script runs in a sandbox that denies everything it does not allow:

- **macOS**: the system's `sandbox-exec`. The script writes only in your
  allowed folders and a private temporary folder, removed after the call.
  It cannot open your other terminal windows. Docker, launchd jobs,
  `open`, AppleScript and `defaults write` have no effect, network on or
  off. Every process the script starts is stopped when the call ends.
- **Linux**: [bubblewrap](https://github.com/containers/bubblewrap)
  (`bwrap`), which you install from your distribution. The system is
  read-only for the script, which writes only in your allowed folders and
  its private temporary folder. The sockets of the system's services
  (Docker, the session bus, the display) are out of reach.

**Let scripts reach the network**, in the module's settings, is off by
default: a script cannot send anything out, nor even look up a name
(DNS). Turned on, it allows outbound connections and name lookups, and
nothing else. On Linux the script then gets a network of its own through
[pasta](https://passt.top) or slirp4netns, which you install from your
distribution; without either, a script that needs the network is refused
and the assistant tells you why.

Even inside your allowed folders, a script cannot:

- change what would run later outside the sandbox: your shell's startup
  files (`.zshrc`, `.bashrc`, `.profile`…), the folders of programs started
  at login (`~/Library/LaunchAgents`, `~/.config/autostart`), `~/.ssh/config`,
  `~/.gitconfig`, and on macOS a repository's `.git` folder, its
  configuration and its hooks. So on macOS `git init`, `git clone` and
  `git config` fail in a script, while `git status`, `commit`, `fetch` and
  `pull` work;
- read your credentials: `~/.ssh`, `~/.aws`, `~/.netrc`, the token of
  `gh`, Docker's and Kubernetes' configuration, `~/.gnupg`, your keyrings
  and keychains, `~/.password-store`, and your browsers' cookies and
  profiles;
- reach Kleia's protected zones, even by renaming a folder above them.

What the sandbox does not do: a script can read the rest of your disk. On
Linux, a file of the lists above that does not exist yet can be created,
and a repository's `.git` folder is not protected. On macOS,
`launchctl print` can still list your user's services; no effect follows
from that listing. A script that only reads can still tell the assistant
what it read: approve only the scripts you understand.

### Without a sandbox

Windows has no such sandbox, nor Linux without bubblewrap: scripts are
refused there, unless you turn on **Run scripts without a sandbox where the
system has none** in the module's settings. A script then runs with all
your rights, and the approval window says so: "None: the script runs with
all your rights". Leave it off unless you review every script.

## GitHub CLI

The **GitHub CLI** module runs [`gh`](https://cli.github.com) as you
signed it in, in a terminal, with `gh auth login`: Kleia never reads or
stores its token. If `gh` is not signed in, the assistant tells you to run
that command.

- **Reads on their own**: pull requests and issues (list, view, diff,
  checks), repositories, releases, workflow runs, labels, searches, and
  `gh api` with `GET` (or a GraphQL query).
- **Asks**: creating or editing an issue or a pull request, commenting,
  reviewing, creating a label, and `gh api` with any other method. The
  approval window shows the method and the path of an API call.
- **Asks every time**: merging or closing a pull request, closing or
  deleting an issue, deleting a release, deleting or archiving a
  repository, `gh api` with `DELETE`.
- **Never**: `gh auth`, `gh secret`, `gh variable`, `gh extension`,
  `gh alias`, `gh config`, SSH and GPG keys, codespaces. `gh api` cannot
  read a file into a field, or send headers other than `Accept` and
  `X-GitHub-Api-Version`.

**GitHub host**: `gh` reaches only this host, `github.com` by default, or
the host of your GitHub Enterprise server. A repository is written
`OWNER/REPO`; an address (of a repository, a pull request or an issue, or
given to `gh api`) must be on that host, and anything else is refused
before `gh` starts.

**Allowed repositories**: leave the list empty to let the assistant reach
any repository your sign-in reaches, or list `owner/name` or `owner/*`, one
per line. Once the list is set:

- a call must name its repository, and any other is refused; the address
  of a pull request or an issue names its repository, which is checked too;
- a search stays in the list: its `repo:`, `org:` and `user:` qualifiers,
  its `--owner` and the owner in `gh repo list OWNER` must be allowed (an
  owner is allowed whole by `owner/*`; listing its repositories needs only
  one of them in the list). A search of issues or pull requests must say
  where it looks (`--repo`, `--owner` or a `repo:` qualifier), and cannot
  use `OR` or `NOT`, which could widen it;
- `gh api` reaches only the paths `repos/OWNER/REPO/…` of an allowed
  repository: GraphQL, an address or any other path is refused.
