# 0078 – The user's configuration zones

- Status: accepted
- Date: 2026-11-26
- Amends: [0054](0054-bash-tool-sandbox.md) in part (what the bash sandbox
  hides: the user's secret zones besides Kleia's protected zones)

## Context

Inside an allowed folder, the files module writes at the automatic level.
Some files there make a later program run a command outside any approval:
a repository's `.git/config` and `.git/hooks/*` (run by the next `git`), the
user's `~/.gitconfig`, `~/.ssh/config`, the shell startup files and the
fish or PowerShell profiles (run by the next terminal). Others are secrets:
a private key of `~/.ssh` or a plaintext token of `~/.git-credentials`
would reach the model once read. When the user allows their home folder,
all of them are within reach.

`fsguard` only knows the protected zones it is given, and
`appdirs.Dirs.Protected()` only lists Kleia's own folders (configuration,
data, plugins, journal): `appdirs` is where Kleia keeps its files, not a
catalogue of the user's.

## Decision

**`fsguard` owns built-in zones, hard-coded, not configurable.** `fsguard.New`
keeps its signature; it computes the zones from the home folder
(`os.UserHomeDir`) and from `$XDG_CONFIG_HOME` when it is set and absolute,
and resolves them like any path, so that a symlinked dotfile protects its
target; a zone below a file (`~/.config` being a file) cannot exist and is
kept as written. **`New` fails when the home folder is unknown or not
absolute**: the guard fails closed rather than leave the zones unprotected.
On Windows a path is compared to the zones once the trailing dots and spaces
of its components are dropped, as Win32 does, and a component holding `:`
(an NTFS stream) is refused.

**Paths are resolved step by step.** `fsguard` no longer calls
`filepath.EvalSymlinks`: it walks the path component by component (`Lstat`,
then `Readlink` for a link, a relative target taken from the link's own
folder, `..` from the real folder), at most 40 links, beyond which the
resolution fails (a loop of links). It records every link met and the path
it pointed to. A dangling link resolves to its target, recursively, since a
write through it creates the target. The part of the path that does not
exist yet is appended as written. On Windows a reparse point `Readlink`
cannot read (a mount point) is resolved by `EvalSymlinks` for that prefix,
and the existing part is named as the system names it (short names, case).

- **Secret zones**, neither read nor written: `~/.ssh`,
  `~/.git-credentials`, `~/.config/git/credentials`,
  `$XDG_CONFIG_HOME/git/credentials`; rclone's configuration, which holds
  the tokens of every cloud remote (E13-11,
  [ADR 0075](0075-rclone-remote-locations.md)): `~/.config/rclone`,
  `~/.rclone.conf`, `$XDG_CONFIG_HOME/rclone`, and `%APPDATA%\rclone` on
  Windows. The `rclone.conf` rclone reads next to its own program is no
  zone of the home folder: the composition root adds it to Kleia's
  protected zones when it finds rclone at start (ADR 0075).
- **Write-only zones**, read but never written: `~/.gitconfig`,
  `~/.config/git`, the zsh startup files (`.zshrc`, `.zshenv`, `.zprofile`,
  `.zlogin`, `.zlogout`), the bash ones (`.bashrc`, `.bash_profile`,
  `.bash_login`, `.bash_logout`) and `.profile`, `~/.config/fish`,
  `~/.config/powershell`, `~/Documents/PowerShell`,
  `~/Documents/WindowsPowerShell`, and `$XDG_CONFIG_HOME/{git,fish,powershell}`.
- **The `.git` rule**: a write is refused when a component equal to `.git`
  appears in the path as given (absolute, cleaned), in any link the
  resolution passed through or the path it pointed to, or in the final
  path, compared after the file system's case folding and, on Windows,
  after trimming the trailing dots and spaces it ignores. A `.git` that is
  itself a link (a repo-tool checkout: `proj/.git` →
  `.repo/projects/proj.git`) or that a chain of links passes through is
  caught. The zones are compared to the final path.
  Only the path is checked, never a folder's contents: a folder that
  contains a repository can be moved or renamed, a path into `.git` cannot.

`Check(path, Write)` refuses the `.git` rule, a path within a write-only or
secret zone, and a folder that contains one (the existing "folder
containing a zone" rule). `Check(path, Read)` also refuses the secret
zones. `fsguard.OutsideProtected(path, protected, access)` takes the access:
the save dialog passes `Write` (the `.git` rule, the write-only and secret
zones), the attach dialog `Read` (the secret zones).

**The bash sandbox hides the secret zones** (`fsguard.SecretZones()`):
`SandboxPolicy.Hidden` is Kleia's protected zones plus them. The sandbox
adapter is unchanged.

**The refusal codes are unchanged**: `files.protected_zone` (its message no
longer names Kleia's own folders), `attachment.save_protected` in the save
dialog. `ErrProtected` reads "path in a protected zone".

## Consequences

- Every guard applies the zones without a change at its call site: the
  files module, the command-line tools (a `PathOut` into `.git` is
  refused), bash's working folder, the knowledge indexer, the search walk
  (which checks every file and folder it visits, so no line of `~/.ssh`
  reaches the model).
- A write to the home folder itself, `~/.config` or `~/Documents` is
  refused: each contains a zone.
- Git over SSH from a `bash.run` script no longer sees the keys. The git
  profile of the command-line runner is not sandboxed and uses
  `SSH_AUTH_SOCK`.
- Known limits, recorded for follow-up tickets:
  - a bare repository (`project.git/hooks`) is missed by the name rule, and
    so is the git folder a `.git` file points to (`git init
    --separate-git-dir`, a worktree's folder outside `.git`), when it is
    reached by its own path rather than through a `.git` link;
  - a Documents folder redirected (OneDrive) leaves its PowerShell profile
    unprotected;
  - inside the bash sandbox the write-only zones stay writable in the
    allowed folders: bubblewrap cannot express "`.git` anywhere";
  - bubblewrap hides folders only: on Linux, the git credentials files stay
    readable to a script;
  - other autostart locations (LaunchAgents, systemd user units, crontab),
    editor rc files, other shells, other secret files (`.netrc`,
    `~/.aws/credentials`) and `$ZDOTDIR` are not covered.
