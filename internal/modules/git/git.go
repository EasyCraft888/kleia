// Package git is the git profile of the CLI runner (E13-10, ADR 0053,
// ADR 0073): what the assistant may run of `git`, by effect class.
//
// Reading (status, log, diff, show, blame, the list of branches, clean -n)
// runs on its own; adding, committing, checking out a branch, creating or
// deleting a merged branch and a reset that keeps the work are writes;
// pushing, a hard reset, clean -f and the forms that discard work
// (checking out files or forcing, branch -D, commit --amend) are
// destructive. Anything else is refused, and git's global options cannot be
// given: the first argument must be an allowlisted subcommand.
//
// Refine finds the repository in Go, checks its work tree, git folder,
// shared repository and borrowed objects with fsguard (and that its git
// folders hold nothing but folders and regular files), refuses a
// repository whose own configuration can run a program or whose index
// names a path outside its work tree, refuses a change to a work tree
// holding another repository, and pins git to it with --git-dir and
// --work-tree, after -c options that turn hooks, fsmonitor, pagers,
// colours, signature programs and submodules off. The user's global and
// system configuration is used as it is.
package git

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// ID is the profile's id: the prefix of its tools (git.read).
const ID = "git"

func with(flags ...cli.Flag) []cli.Flag { return flags }

func flag(names ...string) cli.Flag { return cli.Flag{Names: names} }

func value(names ...string) cli.Flag { return cli.Flag{Names: names, Value: true} }

func raising(e cli.Effect, names ...string) cli.Flag { return cli.Flag{Names: names, Effect: e} }

var (
	quiet  = flag("--quiet", "-q")
	format = value("--format")
	pretty = value("--pretty")
	stat   = flag("--stat")
	names  = flag("--name-only")
	status = flag("--name-status")
)

// Profile is the git profile.
func Profile() cli.Profile {
	return cli.Profile{
		ID: ID, Binary: "git",
		Description: "git: read and change a repository of the allowed folders. " +
			"git.read: status, log, diff, show, blame, branch (listing), clean -n. " +
			"git.write: add, commit -m, checkout <branch>, branch <name>, branch -d, reset. " +
			"git.destructive: push to a remote the repository declares, reset --hard, clean -f, " +
			"checkout of files or with -f, branch -D, commit --amend. Hooks never run; no editor or pager opens.",
		Env: []string{
			"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "SSH_AUTH_SOCK",
			"PATH", "LANG", "LC_ALL", "TMPDIR", "TEMP", "TMP", "SystemRoot",
		},
		FixedEnv: []string{
			"GIT_TERMINAL_PROMPT=0", "GIT_EDITOR=false", "GIT_SEQUENCE_EDITOR=false",
			"GIT_OPTIONAL_LOCKS=0", "GIT_ALLOW_PROTOCOL=https:ssh", "GIT_PAGER=cat", "GIT_NO_LAZY_FETCH=1",
		},
		Timeout:  60 * time.Second,
		Commands: commands(),
		Refine:   refine,
	}
}

func commands() []cli.Command {
	return []cli.Command{
		// Read.
		{Path: []string{"status"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			flag("--short", "-s"), flag("--branch", "-b"), flag("--porcelain"), flag("--long"))},
		{Path: []string{"log"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			value("--max-count", "-n"), flag("--oneline"), format, pretty, stat, names, status,
			flag("--graph"), flag("--all"), flag("--patch", "-p"), flag("--reverse"), flag("--no-merges"),
			flag("--decorate"), flag("--follow"), value("--since"), value("--until"), value("--author"), value("--grep"))},
		{Path: []string{"diff"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			flag("--cached", "--staged"), stat, names, status, value("--unified", "-U"),
			flag("--word-diff"), flag("--ignore-all-space", "-w"))},
		{Path: []string{"show"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			stat, names, status, format, pretty, flag("--oneline"), flag("--no-patch", "-s"))},
		{Path: []string{"blame"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			cli.Flag{Names: []string{"-L"}, Value: true, Repeat: true}, flag("-w"), flag("--show-email", "-e"), flag("-s"))},
		// A name makes branch a write (Refine); -d writes, -D and --force discard.
		{Path: []string{"branch"}, Effect: cli.Read, Args: 2, Flags: with(
			flag("--all", "-a"), flag("--remotes", "-r"), flag("--verbose", "-v"), flag("--show-current"),
			raising(cli.Write, "--delete", "-d"), raising(cli.Destructive, "-D"), raising(cli.Destructive, "--force", "-f"))},
		// Read with -n; -n or -f is required (Refine).
		{Path: []string{"clean"}, Effect: cli.Read, Args: -1, DashDash: true, Flags: with(
			flag("--dry-run", "-n"), raising(cli.Destructive, "--force", "-f"), flag("-d"), flag("-x"), quiet)},
		// Write.
		{Path: []string{"add"}, Effect: cli.Write, Args: -1, DashDash: true, Flags: with(
			flag("--all", "-A"), flag("--update", "-u"), flag("--verbose", "-v"))},
		{Path: []string{"commit"}, Effect: cli.Write, Args: -1, DashDash: true, Flags: with(
			cli.Flag{Names: []string{"--message", "-m"}, Value: true, Repeat: true}, flag("--all", "-a"),
			raising(cli.Destructive, "--amend"), flag("--allow-empty"), value("--author"), flag("--signoff", "-s"), quiet)},
		// Files, "--" or -f make checkout destructive (Refine).
		{Path: []string{"checkout"}, Effect: cli.Write, Args: -1, DashDash: true, Flags: with(
			raising(cli.Destructive, "--force", "-f"), quiet)},
		{Path: []string{"reset"}, Effect: cli.Write, Args: -1, DashDash: true, Flags: with(
			raising(cli.Destructive, "--hard"), flag("--soft"), flag("--mixed"), quiet)},
		// Destructive.
		{Path: []string{"push"}, Effect: cli.Destructive, Args: -1, Flags: with(
			flag("--set-upstream", "-u"), flag("--tags"), flag("--dry-run", "-n"), flag("--verbose", "-v"), quiet)},
	}
}

// neutralised are the -c options before every subcommand: the repository's
// hooks, fsmonitor, untracked cache (an index extension naming folders
// Kleia does not check), pager and colours are off, the index is loaded
// sequentially as Kleia parsed it (a threaded load reads entries from the
// offsets its IEOT extension names), nothing is signed, and
// checking a signature (log --format=%G?, say) runs no program but false
// (gpg.program, gpg.x509.program, gpg.ssh.program); and
// a submodule is shown by its commit, never by a git run inside it (whose
// own configuration Kleia does not read).
func neutralised() []string {
	return []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "core.untrackedCache=false",
		"-c", "index.threads=1",
		"-c", "core.pager=cat",
		"-c", "color.ui=false",
		"-c", "gpg.ssh.defaultKeyCommand=",
		"-c", "commit.gpgSign=false",
		"-c", "tag.gpgSign=false",
		"-c", "gpg.program=false",
		"-c", "gpg.x509.program=false",
		"-c", "gpg.ssh.program=false",
		"-c", "submodule.recurse=false",
		"-c", "diff.submodule=short",
		"-c", "status.submoduleSummary=false",
		"-c", "push.recurseSubmodules=no",
	}
}

// beforeSubcommand are the -c options of one subcommand: a push checks the
// server's certificate.
var beforeSubcommand = map[string][]string{
	"push": {"-c", "http.sslVerify=true"},
}

// afterSubcommand are the options right after a subcommand: no external
// diff, no text conversion, no submodule.
var afterSubcommand = map[string][]string{
	"diff":   {"--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short"},
	"show":   {"--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short"},
	"log":    {"--no-ext-diff", "--no-textconv", "--ignore-submodules=all", "--submodule=short"},
	"blame":  {"--no-textconv"},
	"status": {"--ignore-submodules=all"},
}

// numeric are the flags whose value git reads as a number.
var numeric = []string{"--max-count", "--unified"}

// refine classifies what the flags cannot say, then confines the
// repository, checks its configuration and pins git to it.
func refine(call *cli.Call, _ json.RawMessage, guard *fsguard.Guard) error {
	if err := classify(call); err != nil {
		return err
	}
	if err := inline(call); err != nil {
		return err
	}
	if err := confinePaths(guard, call); err != nil {
		return err
	}
	access := fsguard.Write
	if call.Effect == cli.Read {
		access = fsguard.Read
	}
	repo, err := find(guard, call.Dir, access)
	if err != nil {
		return err
	}
	cfg, err := repo.config()
	if err != nil {
		return err
	}
	if err := cfg.unsafe(); err != nil {
		return err
	}
	if err := repo.index(cfg); err != nil {
		return err
	}
	if call.Effect != cli.Read {
		if err := repo.nested(maxEntries); err != nil {
			return err
		}
	}
	details := map[string]string{"repository": repo.root}
	if call.Command.Path[0] == "push" {
		if err := checkPush(call, cfg, details); err != nil {
			return err
		}
	}
	call.Argv = pinned(call.Argv, repo)
	call.Details = details
	return nil
}

// pinned is the argv git receives: the neutralising options, the
// repository, the subcommand and its own neutralising options, then the
// model's arguments.
func pinned(argv []string, repo *repository) []string {
	sub, rest := argv[0], argv[1:]
	out := append(neutralised(), beforeSubcommand[sub]...)
	out = append(out, "--git-dir="+repo.gitdir, "--work-tree="+repo.root, sub)
	out = append(out, afterSubcommand[sub]...)
	return append(out, rest...)
}

// classify raises the class of the forms that discard work, and refuses
// the forms that would wait for an editor or force a push.
func classify(call *cli.Call) error {
	switch call.Command.Path[0] {
	case "branch":
		if len(call.Args) > 0 {
			call.Raise(cli.Write)
		}
	case "checkout":
		if slices.Contains(call.Argv, "--") || len(call.Args) > 1 || len(call.Args) == 1 && pathspec(call.Dir, call.Args[0]) {
			call.Raise(cli.Destructive)
		}
	case "clean":
		if !call.Has("--dry-run") && !call.Has("--force") {
			return cli.Refuse("git clean needs -n (to list what it would remove) or -f (to remove it)",
				errcode.CLIFlagValue, "flag", "--force")
		}
	case "commit":
		if !call.Has("--message") {
			return cli.Refuse(`git commit needs its message: pass -m "<message>" (no editor opens)`,
				errcode.CLIFlagValue, "flag", "--message")
		}
	case "push":
		for _, a := range call.Args[min(1, len(call.Args)):] {
			if strings.HasPrefix(a, "+") {
				return cli.Refuse("a forced push (+refspec) is not allowed", errcode.CLIFlagNotAllowed, "flag", "--force")
			}
		}
	}
	return nil
}

// inline rewrites every flag that takes a value as one argument, in its
// long form (--unified=3, -L1,5 for a flag without one): git reads some of
// them (-U, --format, --pretty) with an optional value, and would take a
// value given as the next argument for a path. The value of a numeric flag
// must be a number.
func inline(call *cli.Call) error {
	argv := call.Argv[:len(call.Command.Path):len(call.Command.Path)]
	rest := call.Argv[len(call.Command.Path):]
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		if tok == "--" {
			argv = append(argv, rest[i:]...)
			break
		}
		name, value, given := strings.Cut(tok, "=")
		f := flagNamed(call.Command, name)
		if f == nil || !f.Value || !strings.HasPrefix(tok, "-") {
			argv = append(argv, tok)
			continue
		}
		if !given {
			i++
			value = rest[i]
		}
		long := longName(f)
		if slices.Contains(numeric, long) && !isNumber(value) {
			return cli.Refuse(fmt.Sprintf("the value of %s must be a number", name), errcode.CLIFlagValue, "flag", name)
		}
		if strings.HasPrefix(long, "--") {
			argv = append(argv, long+"="+value)
		} else {
			argv = append(argv, long+value)
		}
	}
	call.Argv = argv
	return nil
}

func flagNamed(cmd *cli.Command, name string) *cli.Flag {
	for i := range cmd.Flags {
		if slices.Contains(cmd.Flags[i].Names, name) {
			return &cmd.Flags[i]
		}
	}
	return nil
}

// longName is a flag's long spelling, or its only one.
func longName(f *cli.Flag) string {
	for _, n := range f.Names {
		if strings.HasPrefix(n, "--") {
			return n
		}
	}
	return f.Names[0]
}

func isNumber(s string) bool {
	if s == "" || len(s) > 9 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// confinePaths checks every positional argument and every flag value that
// names an existing path: git diff given a path outside the work tree
// compares files as --no-index does, and would read it wherever it is.
func confinePaths(guard *fsguard.Guard, call *cli.Call) error {
	values := slices.Clone(call.Args)
	for _, v := range call.Flags {
		values = append(values, v...)
	}
	for _, a := range values {
		if a == "" {
			continue
		}
		p := a
		if !filepath.IsAbs(p) {
			p = filepath.Join(call.Dir, p)
		}
		if _, err := os.Lstat(p); err != nil {
			continue // a revision, or a path git will not find either
		}
		if _, err := guard.Check(p, fsguard.Read); err != nil {
			return cli.Refuse(fmt.Sprintf("%s is outside the allowed folders", a), errcode.FilesOutsideFolders, "path", a)
		}
	}
	return nil
}

// pathspec tells whether checkout's single argument would be read as files
// rather than a branch: it names an existing path, or holds pathspec magic
// or a wildcard.
func pathspec(dir, arg string) bool {
	if strings.HasPrefix(arg, ":") || strings.ContainsAny(arg, "*?[") {
		return true
	}
	_, err := os.Lstat(filepath.Join(dir, arg))
	return err == nil
}

// checkPush refuses a push that does not name a remote the repository
// declares with an address, and shows the remote and its address. A push
// without a remote is refused rather than resolved: which remote git
// would choose depends on the current branch, which Kleia would have to
// read as git does (a reftable HEAD, say).
func checkPush(call *cli.Call, cfg config, details map[string]string) error {
	if len(call.Args) == 0 {
		return cli.Refuse("git push needs the remote to push to: name it (origin, say), one the repository declares",
			errcode.GitRemoteRequired)
	}
	remote := call.Args[0]
	urls := cfg.pushURLs(remote)
	if len(urls) == 0 || slices.Contains(urls, "") {
		return cli.Refuse(fmt.Sprintf("%q is not a remote of this repository with an address: push to a remote its configuration declares", remote),
			errcode.GitRemoteNotAllowed, "remote", remote)
	}
	details["remote"] = remote
	details["url"] = strings.Join(urls, ", ")
	return nil
}
