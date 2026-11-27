# 0073 – Git profile: repository confinement and untrusted repository config

- Status: accepted
- Date: 2026-11-26
- Supplements: [0053](0053-allowlisted-cli-runner.md) (the git profile)
- Amends: [0053](0053-allowlisted-cli-runner.md) in part (the `Refine`
  signature; § Consequences, "a program's own configuration is used as the
  user set it up", which no longer holds for a repository's own
  configuration)

## Context

[ADR 0053](0053-allowlisted-cli-runner.md) runs an installed program through
a profile: an allowlist of subcommands and flags, paths checked by
`fsguard`, one tool per effect class. `git` does not fit that model as it
stands, for four reasons.

- **git finds its repository itself.** From the working folder it walks up
  to the first `.git`, which may be a file naming a git folder elsewhere
  (`gitdir:`), whose `commondir` names yet another, whose
  `objects/info/alternates` borrows objects from anywhere. A working folder
  inside an allowed folder can therefore have git read and write outside
  them. The profile format checks the paths of the argv, not these.
- **The repository's own configuration runs programs.** `.git/config` is
  written by whoever made the repository, not by the user: `core.fsmonitor`,
  `core.sshCommand`, `diff.external`, a `filter` driver, `include.path`,
  `pager.log`, a `credential.helper`… each runs a command of its choice the
  first time git reads the configuration. A cloned or downloaded repository
  is untrusted content ([ADR 0048](0048-configurable-contamination.md)).
- **git runs hooks**, from `.git/hooks` or `core.hooksPath`, on commit,
  checkout, push.
- **git trusts its index.** The paths `.git/index` lists are taken as they
  are written: whoever wrote the repository can list `../../secret.txt` or
  `.git/hooks/pre-commit`, which `git diff` then reads and `git checkout`
  writes. Confining the folders does not confine those paths.

## Decision

**`Refine` receives the guard.** `cli.Profile.Refine` becomes
`func(call *Call, config json.RawMessage, guard *fsguard.Guard) error`; the
runner passes the guard it already built for the call's allowed folders.
`Refine` may read files to check a path it finds itself; it still never
runs the program. gh and pandoc ignore the new parameter.

**The repository is found in Go and confined.** The git profile's `Refine`
walks up from the working folder to the first `.git`. A folder is the git
folder; a file is read for `gitdir:`; the git folder's `commondir`, then
`<commondir>/objects/info/alternates` (and the alternates of alternates, to
git's depth of 5) are read. Each part must pass `guard.Check` before
anything in it is read; the one file read before its folder has passed is
the `.git` file that names the git folder, which sits in the work tree
(checked first). Every file Refine reads is read only if it is a regular
file (`Lstat`, then opened without blocking where the platform allows and
checked again on its handle): a FIFO would block it for ever. Kleia reads these
files no more loosely than git does, and refuses with
`git.repo_outside_folders` one git could read otherwise: a `.git` file or a
`commondir` of more than one line, with a carriage return or trailing
spaces (git keeps them in the path), an alternates file with a carriage
return, and an alternates line that starts with a quote but is not one
C-quoted path ending the line (git reads what follows the closing quote as
another entry: `"x"X/abs/outside/.git/objects` borrows from
`/abs/outside/.git/objects`).

**Only folders and regular files in a git folder.** `fsguard` checks a folder, not what git finds
in it: a symbolic link `.git/objects`, `.git/refs`, `.git/packed-refs`,
`.git/index`, `.git/HEAD`, `.git/config`, `.git/logs`, `.git/worktrees`,
`.git/modules`, `objects/<xx>` or `objects/pack` pointing elsewhere makes
git read and write there. Once the git folder has passed the guard, it is
walked with `filepath.WalkDir`, which does not follow links, and any entry
that is neither a folder nor a regular file (a symbolic link, a junction or
another reparse point; a FIFO, a socket, a device, which reading would
block on or reach another file) is `git.repo_outside_folders` with its
path; then the
commondir (the linked git folder inside it is not walked twice), then each
alternate object folder, whose `info/alternates` is read only after that
walk. A link is refused even when it points inside the allowed folders:
git never writes one there, and a link that resolves inside today may not
tomorrow. The walks share a budget of 200 000 entries; a repository over it
is refused with the same code rather than half checked.

**The index is untrusted too.** git trusts the paths its index names:
an entry `../../outside/secret.txt` or `/abs/outside/secret.txt` makes
`git diff` (a read, run without approval) print a file outside the work
tree, `notes/../../../outside/x.sh` makes `git checkout notes` (taken as a
pathspec) write one, and `.git/hooks/pre-commit` makes `git checkout -- .`
write a hook into the git folder, for the user's next commit in a
terminal. For every class, `Refine` parses `<gitdir>/index` in Go, as
git's `read-cache.c` does: versions 2, 3 and 4 (path prefix compression),
the extended flags (only those git understands), the hash size of the
repository's object format, and the extensions (an unknown one is skipped
only when git would skip it, its signature starting with an uppercase
letter). A split index (the `link` extension) builds on
`<gitdir>/sharedindex.<hash>`, which must be a regular file and is parsed
and checked the same way; only an entry of the split index may leave its
name to it, and a shared index that splits again is refused. No index is
fine. Every path is refused that git's `verify_path` refuses, or that
could leave the work tree on some file system: empty, absolute, a `.` or
`..` component, an empty component, a component a file system reads as
`.git` (case folded; HFS+ ignoring the code points it ignores; NTFS's
`git~1`, trailing dots and spaces, an alternate stream such as
`.git::$INDEX_ALLOCATION`), a backslash, a drive prefix `X:`, a NUL; a
directory entry of a sparse index ends with `/`; a symbolic link may not
be named as git's own files (`.gitmodules`, `.gitattributes`, `.gitignore`,
`.mailmap`, or an NTFS short name). An index that does not parse, or over
64 MiB or 1 000 000 entries, is refused too: `git.unsafe_index`, with the
entry's path or the index file's. git checks the index checksum itself.
Neutralising options could not do this: git has none that confines the
index's paths. The untracked cache (the `UNTR` extension) names folders of
the work tree too, which git trusts while it is in use; rather than parse
it, Kleia passes `-c core.untrackedCache=false`, under which git drops it
unread (below). Refusing an index carrying it was the stricter
alternative, but the user's own `core.untrackedCache=true` (set by
`feature.manyFiles`) would then have every repository refused. Kleia's
parse reads the entries one after the other, as git does when it loads
the index in one thread; with `index.threads` on (the user's
configuration may set it), git loads blocks of entries from the offsets
the `IEOT` extension names, so an entry hidden in the body of an
extension Kleia skips (`ZZZZ`, say) would be read: the sequential parse
matches git only because Kleia passes `-c index.threads=1`. The
extensions it skips otherwise (`TREE`, `REUC`, `EOIE`, `IEOT`) carry no
path git opens in the work tree under the allowed subcommands: the cache
tree names trees git writes as objects, not files; the resolve-undo
records name paths, but git turns them back into index entries only on
`checkout --merge`, `restore --merge` or `update-index --unresolve`, none
of which Kleia allows; `EOIE` and `IEOT` only locate the extensions and
the entries, and are not followed with one thread.

| Part | Access checked |
|---|---|
| work tree root | `Read` for a read call, `Write` otherwise |
| git folder, commondir, alternates | `Read`, always |

The git folder is checked for reading even for a write call: git writes its
own folder, which the user never edits, and `fsguard` refuses writes to a
path with a `.git` component (E13-26), so a `Write` check would refuse
every repository. The commondir and the alternates are checked on their
own, even when the git folder passes. No `.git` (a bare repository
included) is `git.not_a_repository`; a part outside is
`git.repo_outside_folders` with its path. A positional argument, and a flag's value, that names an existing
path must be in the allowed folders too (`files.outside_folders`): given a
path outside the work tree, `git diff` compares files as `--no-index` does.
Every flag that takes a value reaches git as one argument in its long form
(`--unified=3`, `--max-count=5`, `--format=%s`, `--message=…`; `-L1,5`,
which has none): git reads `-U`, `--format` and `--pretty` with an optional
value, so `diff -U /outside/secret f` would take the path for a file to
compare. `--unified` and `--max-count` take only a number
(`cli.flag_value`).
git is then pinned to what was
checked: `--git-dir=<git folder> --work-tree=<root>` before the subcommand,
and `Details.repository` shows the root in the approval window.

**Global options are refused by construction.** The argv's first token
must be an allowlisted subcommand, so `-c`, `-C`, `--git-dir`,
`--exec-path` never reach git from the model. `--upload-pack`,
`--receive-pack`, `--exec` are not declared. An alias cannot shadow a
builtin, and an alias name is not a subcommand.

**Neutralised, always.** Kleia's own options go before the subcommand,
so no hook runs, with no setting to turn them back on:

```text
-c core.hooksPath=<os.DevNull> -c core.fsmonitor=false
-c core.untrackedCache=false -c index.threads=1 -c core.pager=cat
-c color.ui=false -c gpg.ssh.defaultKeyCommand= -c commit.gpgSign=false
-c tag.gpgSign=false -c gpg.program=false -c gpg.x509.program=false
-c gpg.ssh.program=false -c submodule.recurse=false -c diff.submodule=short
-c status.submoduleSummary=false -c push.recurseSubmodules=no
```

and, on `push` only, `-c http.sslVerify=true`. Right after the subcommand:
`--no-ext-diff --no-textconv --ignore-submodules=all --submodule=short` on
`diff`, `show` and `log`, `--no-textconv` on `blame`,
`--ignore-submodules=all` on `status`. A submodule's git folder is not
checked by Kleia, so git must never run inside one: with
`diff.submodule=diff` (in the user's configuration, say), `git show` would
run `git diff` in the submodule, and that one its own `diff.external`.
These options cover the reads. They do not cover the writes: `git add -A`,
`git add .`, `git add <submodule>` and `git commit -a` ask a submodule, or
an embedded repository (a `.git` below the work tree's root that is not
registered), for its status, and that `git status` runs the filters its own
configuration names (`filter.<driver>.clean`), which Kleia never read.

**No write in a work tree that holds another repository.** A write or
destructive call is refused with `git.nested_repository` and the path found
when the work tree holds `.gitmodules` at its root, when
`<commondir>/modules` exists, or when a walk of the work tree (the
top-level `.git` skipped, links not followed, the budget above) finds a
`.git` file or folder, its name compared case-insensitively; a work tree
over the budget is refused too, its root named. Reads stay allowed: the
options above neutralise them. Vetting every nested repository's
configuration as the top one's was the alternative; refusing is simpler
and fails closed. The
signing options are defence in depth: the repository cannot set
`gpg.ssh.defaultKeyCommand` (below), the user's configuration could still
turn signing on. Checking a signature runs a program too: `log
--format=%G?` (or `%GS`, `%GK`…) on a commit carrying a `gpgsig` header,
which anyone who wrote the repository can forge, runs `gpg.program`,
`gpg.x509.program` or `gpg.ssh.program` as the signature's kind says,
programs the user's configuration may name. All three are set to `false`:
a signature is never verified under Kleia (`%G?` prints `N` or `E`). The environment is fixed
(`GIT_TERMINAL_PROMPT=0`, `GIT_EDITOR=false`, `GIT_SEQUENCE_EDITOR=false`,
`GIT_OPTIONAL_LOCKS=0`, `GIT_ALLOW_PROTOCOL=https:ssh`, `GIT_PAGER=cat`,
`GIT_NO_LAZY_FETCH=1`, so git never fetches a missing object on its own); of
Kleia's environment only `HOME`, `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`,
`XDG_CONFIG_HOME`, `SSH_AUTH_SOCK`, `PATH`, `LANG`, `LC_ALL`, `TMPDIR`,
`TEMP`, `TMP` and `SystemRoot` pass. No `GIT_*` variable passes through;
`GIT_CONFIG_COUNT` is not used (it fails open on git before 2.31). These
options and the pinned repository show in the approval window's command
line.

**The repository's own configuration is untrusted.** `<commondir>/config`
and `<gitdir>/config.worktree` are parsed in Go. A file that does not parse,
or one that sets a variable outside an **allowlist**, is refused with
`git.unsafe_config` and the variable's name, before git runs. A denylist of
the variables that run a program was not enough: git keeps adding them
(`gpg.ssh.defaultKeyCommand` runs a command on a signed commit,
`blame.ignoreRevsFile` and `core.attributesFile` read a file anywhere,
`http.proxy` reroutes a connection, `remote.*.push`, `remote.*.mirror`,
`push.default`, `branch.*.pushRemote` and `remote.pushDefault` change what a
push sends and where). The allowlist is what `git init`, `git clone`, a
linked work tree, a submodule checkout and branch tracking write, and the
author; the patterns are matched case-insensitively, `*` standing for any
subsection, and some values are checked too:

```text
core.repositoryformatversion core.filemode core.bare core.logallrefupdates
core.ignorecase core.precomposeunicode core.symlinks core.autocrlf core.eol
core.safecrlf core.sparsecheckout core.worktree
extensions.objectformat (sha1 | sha256)
extensions.worktreeconfig (a boolean)
extensions.refstorage (files | reftable)
remote.*.url remote.*.pushurl
remote.*.fetch ([+]<src>:refs/remotes/<that remote>/…)
branch.*.remote branch.*.merge branch.*.rebase
submodule.*.url submodule.*.active
user.name user.email init.defaultbranch pull.rebase
```

`core.worktree` (which a submodule's git folder holds) is overridden by
`--work-tree`. The extensions are named one by one: an extension git knows
changes how it reads the repository, and some apply even under format
version 0 (`extensions.partialClone` has git fetch a missing object from
the remote it names, on a read), so a wildcard would let the repository
turn them on; any other `extensions.*` is `git.unsafe_config`. A fetch
refspec is accepted only when its destination (after the last `:`, a
leading `+` allowed) is under `refs/remotes/<its remote>/` and has no `..`:
one writing `refs/heads/*` would move the user's branches on their next
fetch in a terminal. The user's
global and system configuration is used as the user set it up: it is
theirs.

**Pinning bypasses git's ownership check.** git refuses on its own a
repository owned by another user (`safe.directory`), but not one named by
`--git-dir`: Kleia's pinning turns that check off. The allowlist above, not
git, is the defence against a repository someone else wrote.

**Classes.** Read: `status`, `log`, `diff`, `show`, `blame`, `branch`
without a name, `clean -n`. Write: `add`, `commit -m`, `checkout <branch>`,
`branch <name>`, `branch -d`, `reset` without `--hard`. Destructive:
`push`, `reset --hard`, `clean -f` (with `-d`, `-x`), and the forms that
discard work: `checkout` with a pathspec (`--`, a second argument, an
existing path, a wildcard or pathspec magic) or `-f`, `branch -D` or
`--delete --force`, `commit --amend`. Refused: every other subcommand
(`rebase`, `fetch`, `pull`, `stash`, `switch`, `restore`, `tag`, `merge`,
`clone`, `remote`…), `-i`/`--interactive` and `-p`/`--patch` on `add`,
`commit`, `checkout`, `commit -F`, a `commit` without `-m` (the refusal tells
the model to pass it: no editor ever opens), `clean` without `-n` or `-f`,
and a forced push (`--force`, `--force-with-lease`, a `+refspec`).

**A push goes only to a named, declared remote.** `push` must name its
remote as its first positional argument: without one it is
`git.remote_required`, whose message tells the model to name it. Which
remote git would choose depends on the current branch, which Kleia would
have to read as git does (a `reftable` HEAD is not the `HEAD` file), so it
is not resolved. The remote must be one the repository's configuration
declares with an address, none of them empty (`git.remote_not_allowed`
otherwise, an address included); the window shows `Details.remote` and
`Details.url` (its `pushurl`s, else its `url`s). `push.default` and
`remote.*.push` cannot be set by the repository, so what a push sends
follows the user's configuration.

## Consequences

- A repository whose configuration sets anything outside the allowlist is
  refused: a setting a tool such as Git LFS (`filter.lfs.*`) wrote locally,
  an alias, a `gc`, `http` or `push` setting. The user moves such settings to
  the global configuration, where they are trusted; the allowlist grows by
  amending this ADR, one vetted key at a time.
- The user's global configuration is trusted, and the repository's files
  can select what it defines: `.gitattributes` in the work tree and
  `.git/info/attributes` name a `filter`, `diff` or `merge` driver, and a
  driver the user's global configuration defines (Git LFS's
  `filter.lfs.*`, say) runs on the files the repository says. That follows
  from trusting the global configuration, and is accepted.
- The push address shown is the one the repository's configuration gives:
  the user's global `url.<base>.pushInsteadOf` (or `insteadOf`) may rewrite
  it before git connects. That rewriting is the user's own.
- A write is refused in a work tree holding a submodule or an embedded
  repository, a linked work tree checked out inside it included, and in one
  over 200 000 entries (a `node_modules`, say); reads still run.
- A repository whose index names a path git accepts on Unix but another
  file system reads otherwise (a backslash, a `c:` prefix, `.git.` or
  `git~1` as a component, a symbolic link named as an NTFS short name) is
  refused on every platform, for every class: such a repository could not
  be checked out on Windows either. A repository written by git with
  ordinary paths, a split or sparse index included, passes.
- A signature is never verified under Kleia: `%G?` shows `N` or `E`, and
  the user checks signatures in a terminal.
- Repository hooks never run under Kleia, including the user's own:
  pre-commit checks run when the user commits in a terminal.
- `fsguard` alone no longer says what git may touch: the profile's
  `Refine` is part of the review of the git profile, and its unit tests
  cover the allowlist and each family of variables it keeps out.
- A profile can now confine what its program discovers, not only its argv:
  a later profile that finds its own project files (a build tool) reuses
  the guard the same way.
