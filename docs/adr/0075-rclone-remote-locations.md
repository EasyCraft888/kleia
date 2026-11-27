# 0075 – Cloud files through rclone: remote locations and a probe

- Status: accepted
- Date: 2026-11-26
- Supplements: [0053](0053-allowlisted-cli-runner.md) (remote locations,
  the probe, the rclone profile)
- Extends: [0078](0078-user-configuration-zones.md) (rclone's configuration
  is a secret zone)

## Context

[ADR 0053](0053-allowlisted-cli-runner.md) checks every path argument with
`fsguard` and passes it absolute. `rclone` (E13-11), which reaches the
user's cloud storage, does not fit that rule as it stands.

- **One positional argument is local or remote.** `rclone copy
  gdrive:Board/deck.pdf inbox` reads a remote and writes a local folder;
  `rclone copy report.pdf gdrive:Board` does the reverse. A command's
  positional arguments had a single kind, so either every argument went
  through `fsguard` (and `gdrive:Board` was refused as outside the allowed
  folders) or none did (and a local destination escaped it).
- **A remote may be this computer.** A remote named in the call is only a
  name: rclone's configuration says what it is. A remote of type `local`
  is a folder of the computer, past `fsguard`; `alias`, `union`, `combine`,
  `chunker`, `compress`, `hasher` and `cache` wrap another remote, a local
  folder included; `sftp`, `smb`, `webdav`, `ftp`, `http` and `hdfs` may be
  this computer or its network. A location can also define its remote
  inline (`:local:/etc`, `gdrive,root_folder_id=x:`), which no setting
  names.
- **rclone overwrites by default.** `rclone copy` replaces a destination
  file that differs; only `--ignore-existing` leaves it as it is.

## Decision

**Remote locations.** `cli.Command.ArgKinds` replaces `ArgKind`: one kind
per position, the last one repeats, an empty list means `Plain` (pandoc:
`[]cli.Kind{cli.PathIn}`). Two kinds join `PathIn` and `PathOut`:
`LocationIn` (a source) and `LocationOut` (a destination). A profile whose
commands take a location has a `Remote(arg) (remote string, ok bool)` hook;
`cli.Check`, called by each profile's unit test, fails a Location kind
without it, and a flag of a Location kind. The runner stays the only path
checker, in `Prepare` and in `Run`:

| Location | Checked | Passed |
|---|---|---|
| remote (`Remote` says so) | recorded once in `Call.Remotes`, for `Refine` | as it is |
| local `LocationIn` | `fsguard`, as a tree: in an allowed folder, outside the protected zones, and holding none | absolute |
| local `LocationOut` | `fsguard`, for writing, and walked: holding no link | absolute |

A local source is a tree rclone walks: `rclone copy . gdrive:backup` would
upload a protected zone the folder holds, so it is checked as `fsguard`
checks a write. `-` is a local path like any other: rclone reads standard
input only with `rcat`, which is forbidden.

`fsguard` checks a location's root only, and rclone writes its
descendants through whatever it finds there: a link `dest/keys → ~/.ssh`
already in the destination would let `rclone copy gdrive:x dest` write
into the SSH folder. So, before the probe, in `Prepare` and in `Run`, the
runner walks each local `LocationOut`, and each local `LocationIn` of a
destructive command (a move deletes its source), with `filepath.WalkDir`,
following no link. An entry that is a symbolic link, a junction or
anything but a folder or a regular file, or that cannot be read, refuses
the call with `cli.location_has_links` {path}; so does a tree of more than
200 000 entries, naming its root. A location that does not exist yet holds
nothing. A link created between the check and the run is not caught: the
walk closes the links already there, which the model cannot make without
another tool's approval.

A local destination also gets fixed filters, right after the
`FixedArgs` and before the model's arguments: `--exclude=.[gG][iI][tT]/**`,
`--exclude=**/.[gG][iI][tT]/**` and `--exclude=.[gG][iI][tT]`, and on
Windows `--exclude=[gG][iI][tT]~*`, `--exclude=**/[gG][iI][tT]~*`,
`--exclude=[gG][iI][tT]~*/**` and `--exclude=**/[gG][iI][tT]~*/**`. A
remote tree holding `.git/hooks/pre-commit` copied into an allowed folder
would otherwise plant a hook ([0078](0078-user-configuration-zones.md)'s
`.git` rule, which `fsguard` applies to the root only); the character
classes match `.GIT`, which macOS and Windows open as `.git`, and on
Windows the 8.3 short name of `.git` (`GIT~1`) opens it too. The `~*`
patterns also exclude an ordinary `git~notes` folder: accepted.

rclone does not apply its rules in the order of the command line
(`fs/filter/rules.go`, `parseRules`): every `--include` and
`--include-from` first, then every `--exclude` and `--exclude-from`, then
every `--filter` and `--filter-from`, where `!` clears all the rules before
it, then an implicit `- **` when there was an include. The position of the
fixed excludes therefore protects nothing: `--include ".git/**"` would
match first, and `--filter "!"` would clear them. So, with a local
destination, `Refine` refuses `--include`, `--include-from`, `--filter`,
`--filter-from` and the `--files-from` flags, with `cli.flag_not_allowed`
{flag} and a text telling the model that only `--exclude` is allowed there;
the `--*-from` flags are not allowlisted and are refused before, they are
listed so that allowing one later keeps it refused. A model's `--exclude`
stays allowed: an exclude never lets a path through. A call with no local
destination (a listing, an upload, remote to remote) keeps every
allowlisted filter.

The excludes go only to the subcommands that obey filters, in a table of
`rclone.go` that a test keeps complete: `copy`, `copyto`, `sync`, `move`,
`moveto` and `delete` (and the reads, which never have a local
destination). `mkdir`, `deletefile`, `purge`, `rmdir` and `rmdirs` ignore
filters and get none: `purge` removes a folder and all it holds whatever
the filters say. The other zones of 0078 lie in the home
folder: the home folder, or any folder that holds one of its zones, is
already refused as a destination by `fsguard`'s "folder containing a zone"
rule, so a copy never lands on `~/.zshrc`.

**A probe.** `cli.Profile.Probe` is a fixed argv, never the model's. When a
call names a remote, the runner runs it after the match and before
`Refine`, in `Prepare` and in `Run`, through `ports.ProcessRunner` with the
profile's `FixedArgs` after it and its environment, for 30 s at most (the
profile's timeout when shorter: a probe lists, it never transfers); a call
whose own context ends meanwhile returns the context's error. Its
standard output goes to `Call.Probe`, read by `Refine` only: it never
reaches the model nor `Details`. A probe that cannot run or exits with a
non-zero status fails the call with the profile's `ProbeFailed` code
(`rclone.probe_failed`), unless `Inspect`, which reads the probe's result
first, gives one. A purely local call runs no probe. `Refine` still does not
run the program: what it needs of it is the probe's output.

**rclone remotes.** The rclone profile's probe is `rclone listremotes
--long`, which prints each remote's name and type. Its `Refine` checks
every remote of the call, in this order:

| Refused | Code |
|---|---|
| a remote defined inline: a leading `:`, or a `,`, `{` or `}` in the name | `rclone.inline_remote` |
| any remote, when the settings list none | `rclone.no_remote` {remote} |
| a name the settings do not list (exact, case-sensitive) | `rclone.remote_not_allowed` {remote} |
| a name the probe does not list | `rclone.remote_unknown` {remote} |
| a type outside `allowedTypes` | `rclone.remote_type_not_allowed` {remote, type} |

`allowedTypes` is a closed list of cloud storage reached through its
provider's API (`drive`, `dropbox`, `onedrive`, `s3`, `b2`, `box`,
`pcloud`, `googlecloudstorage`, `azureblob`, `mega`, `swift`,
`jottacloud`, `koofr`, `yandex`, `zoho`, `protondrive`, `hidrive`,
`sharefile`, `putio`, `opendrive`); each entry is reviewed like a flag.
`s3`, `swift` and `azureblob` take a custom endpoint, which may be this
computer (a MinIO or Azurite on `localhost`): accepted, since that endpoint
is in the user's own configuration, which the model can neither read nor
write, and reaches a storage service, not the computer's files.
`local`, the wrappers, the network file systems and `memory` are refused,
and `crypt` is not supported. The type is read on every call: a remote the
user reconfigures as `local` is refused from the next call on. The settings
are remote names only (`{"remotes": [...]}`); an empty list allows none,
unlike gh, whose empty list allows any repository.

The classifier leans towards remote, as rclone does: a `:` before any `/`
(or `\` on Windows) names a remote, except a one-letter drive on Windows
(`C:\x`). A local file whose name holds a `:` is written `./a:b`.

Kleia never reads rclone's configuration nor its tokens: `rclone.read cat
~/.config/rclone/rclone.conf` would hand every token to the model with no
approval, and a `copyto` could replace the file. rclone's configuration is
a secret zone of `fsguard` (0078), neither read nor written by any tool and
hidden from the bash sandbox: `~/.config/rclone`, `~/.rclone.conf`,
`$XDG_CONFIG_HOME/rclone` when it is absolute, and `%APPDATA%\rclone` on
Windows. rclone itself, a program Kleia starts, still reads it. An
`XDG_*` variable that is not absolute is never passed to a program (the
XDG spec calls it invalid; rclone would resolve `XDG_CONFIG_HOME` against
the working folder the model chose, and read a configuration the model
wrote there).

rclone reads `<folder of its program>/rclone.conf` before any other
location (`fs/config/config.go`, `makeConfigPath`, from
`os.Executable`). That file is no zone of the home folder, so the
composition root (`cmd/assistant`) adds it: at start, it locates rclone
with the locator of the CLI runner and, when it is found, adds
`rclone.conf` next to the path found, and next to its target when the path
is a link, to the protected zones of Kleia, built once and given to every
guard (the files module, the CLI runner, the bash sandbox, the knowledge
indexer, the attachments). Neither read nor written, whether the file
exists or not. When rclone is not found at start, nothing is added: a
rclone installed later, or reached through a changed `PATH`, is covered
after a restart only. Until then, belt and braces, `Refine` refuses every
call, the probe having run, while such a file exists (or cannot be told
missing) and the guard does not protect it, with
`rclone.config_beside_binary` {path}; the runner gives `Refine` the
program's path (`Call.Binary`) and the guard tells a protected path
(`fsguard.Guard.Protects`). No `RCLONE_*`
variable is passed (`RCLONE_CONFIG_PASS` would open an encrypted
configuration, `RCLONE_CONFIG_<NAME>_TYPE` would define a remote), and
`--ask-password=false` is a fixed argument: an encrypted configuration
fails at once, and `Inspect` turns it into `rclone.config_locked`.

**Copy overwrites only through the destructive tool.** `copy` and `copyto`
are writes with `--ignore-existing`. Without it, `Refine` raises them to
destructive and sets `Details.overwrite: yes` (0053: `Refine` may raise,
never lower). `sync`, `move`, `moveto`, `delete`, `deletefile`, `purge`,
`rmdir` and `rmdirs` are destructive; `mkdir` is a write; `ls`, `lsf`,
`lsjson`, `lsd`, `cat`, `size` and `listremotes` are reads. Every call that
names a remote shows `Details.remote`, uploads included. Forbidden, with
`cli.forbidden_command`: `config`, `authorize`, `obscure`, `reveal`,
`serve`, `mount`, `nfsmount`, `rcd`, `rc`, `backend`, `selfupdate`, `link`,
`bisync`, `dedupe`, `cleanup`, `copyurl`, `rcat`, `gendocs`. Not allowlisted,
so refused: `--config`, `--log-file`, `--dump`, `-L`/`--copy-links`,
`--password-command`, every backend flag (`--drive-…`), `--backup-dir`,
`--suffix`, `--delete-…`, and the `--*-from` flags that read a list from a
file. `--transfers` and `--checkers` take 1 to 16; `-v` is given once.

## Consequences

- An approved write can send a file of the allowed folders to a cloud
  remote: an upload is a write, which asks by default
  ([specifications](../design/specifications.md)).
- A local destination, or the source of a move, that holds a link is
  refused, even a harmless one; one of more than 200 000 entries too.
- Each call on a remote runs rclone twice (the probe, then the call), and
  twice more when it asks (in `Prepare`, then in `Run`).
- An encrypted rclone configuration and crypt remotes are not supported.
- With a local destination the model may only exclude: a copy of only the
  PDFs of a remote into an allowed folder is written with `--exclude`, or
  goes through a remote-to-remote step first.
- A rclone found after Kleia started is refused, while a `rclone.conf` lies
  next to it, until Kleia restarts.
- A later profile with remote locations (a backup tool, `scp`) reuses the
  Location kinds and the probe; its type list is part of its review.
