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
