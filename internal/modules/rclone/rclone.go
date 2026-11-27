// Package rclone is the cloud files profile of the CLI runner (E13-11,
// ADR 0053, ADR 0075): what the assistant may run of `rclone`, by effect
// class, on the remotes the user configured in a terminal.
//
// Listing and reading are reads; copy and copyto with --ignore-existing,
// and mkdir, are writes; a copy that may overwrite, sync, move and the
// deletions are destructive. rclone's configuration, sign-in, secrets,
// serving, mounting and the other forbidden subcommands are never run.
//
// A location is a remote ("gdrive:Board") or a local path. A local one is
// checked by the runner's fsguard and passed absolute; a remote one is
// passed as it is, and Refine allows it only when its name is listed in the
// settings and rclone's own configuration, read by the profile's probe
// (rclone listremotes --long) on every call, gives it a cloud type of
// allowedTypes. Kleia never reads rclone's configuration nor its tokens:
// fsguard holds them as secret zones, so no local location reaches them,
// and no RCLONE_* variable is passed: an encrypted configuration is not
// supported (rclone.config_locked).
//
// A local destination holding a link is refused by the runner, and rclone
// never writes a git folder in one (gitExcludes): there, the model may add
// excludes, never an include nor a filter. The rclone.conf rclone reads
// next to its program is a protected zone (StartZones), and refine refuses
// every call while one is not.
package rclone

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/ports"
)

// ID is the profile's id: the prefix of its tools (rclone.read).
const ID = "rclone"

// Config is the module's settings.
type Config struct {
	// Remotes are the names of the remotes the assistant may reach, as
	// rclone lists them, compared exactly; empty: none.
	Remotes []string `json:"remotes"`
}

const configSchema = `{
  "type": "object",
  "properties": {
    "remotes": {
      "type": "array",
      "items": {"type": "string", "pattern": "^[\\w.@ -]+$"},
      "description": "Names of the rclone remotes the assistant may reach, exactly as rclone lists them. Empty: none."
    }
  },
  "additionalProperties": false
}`

// allowedTypes are the rclone backends a remote may be of: cloud storage
// reached through its provider's API. Each entry is reviewed like a flag.
// Refused, by design: local (the computer's own files, past fsguard),
// the wrappers that reach another remote or a local folder (alias, union,
// combine, chunker, compress, hasher, cache), crypt (not supported), the
// network file systems that may be this computer or the local network
// (sftp, ftp, smb, webdav, http, hdfs), and memory.
var allowedTypes = map[string]bool{
	"drive":              true, // Google Drive
	"dropbox":            true,
	"onedrive":           true,
	"s3":                 true, // Amazon S3 and compatible services
	"b2":                 true, // Backblaze B2
	"box":                true,
	"pcloud":             true,
	"googlecloudstorage": true,
	"azureblob":          true,
	"mega":               true,
	"swift":              true, // OpenStack Swift
	"jottacloud":         true,
	"koofr":              true,
	"yandex":             true,
	"zoho":               true,
	"protondrive":        true,
	"hidrive":            true,
	"sharefile":          true,
	"putio":              true,
	"opendrive":          true,
}

func with(flags ...cli.Flag) []cli.Flag { return flags }

func flag(names ...string) cli.Flag { return cli.Flag{Names: names} }

func value(names ...string) cli.Flag { return cli.Flag{Names: names, Value: true} }

func repeated(names ...string) cli.Flag { return cli.Flag{Names: names, Value: true, Repeat: true} }

// Flags shared by several subcommands. Not here, and so refused: --config,
// --log-file, --dump, -L/--copy-links, --password-command, any backend
// flag (--drive-…, --s3-…), --backup-dir, --suffix and --delete-….
var (
	dryRun  = flag("--dry-run", "-n")
	verbose = flag("--verbose", "-v")
	// parallel are the counts --transfers and --checkers accept.
	parallel = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16"}
	filters  = with(repeated("--include"), repeated("--exclude"), repeated("--filter"),
		value("--max-age"), value("--min-age"), value("--max-size"), value("--min-size"),
		value("--max-depth"), flag("--ignore-case"))
	transfer = append(with(dryRun, verbose, flag("--ignore-existing"), flag("--checksum", "-c"),
		flag("--size-only"), flag("--update", "-u"), flag("--no-traverse"), flag("--immutable"),
		flag("--create-empty-src-dirs"),
		cli.Flag{Names: []string{"--transfers"}, Value: true, Values: parallel},
		cli.Flag{Names: []string{"--checkers"}, Value: true, Values: parallel}), filters...)
	listing = append(with(flag("--recursive", "-R"), flag("--fast-list")), filters...)
)

// Kinds of positional arguments.
var (
	in       = []cli.Kind{cli.LocationIn}
	out      = []cli.Kind{cli.LocationOut}
	fromInTo = []cli.Kind{cli.LocationIn, cli.LocationOut}
)

// Profile is the rclone profile.
func Profile() cli.Profile {
	return cli.Profile{
		ID: ID, Binary: "rclone",
		Description: "rclone: list, read and copy files on the user's rclone remotes (cloud storage), " +
			"and between them and the allowed folders. A location is remote:path, for a remote of the settings, " +
			"or a path of the allowed folders. copy and copyto with --ignore-existing never overwrite: " +
			"without it they may, and go to rclone.destructive.",
		Env: []string{
			"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME",
			"PATH", "LANG", "LC_ALL", "TMPDIR", "TEMP", "TMP", "SystemRoot",
			"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy",
		},
		FixedArgs:    []string{"--ask-password=false"},
		Timeout:      10 * time.Minute,
		Commands:     commands(),
		Forbidden:    forbidden(),
		Remote:       remote,
		Probe:        []string{"listremotes", "--long"},
		ProbeFailed:  errcode.RcloneProbeFailed,
		ConfigSchema: json.RawMessage(configSchema), DefaultConfig: json.RawMessage(`{"remotes": []}`),
		Refine:  refine,
		Inspect: inspect,
	}
}

func commands() []cli.Command {
	return []cli.Command{
		// Read.
		{Path: []string{"ls"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: listing},
		{Path: []string{"lsd"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: listing},
		{Path: []string{"lsf"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: append(with(
			flag("--files-only"), flag("--dirs-only"), flag("--dir-slash", "-d"), flag("--absolute"), flag("--csv"),
			value("--format", "-F"), value("--separator", "-s"), value("--hash")), listing...)},
		{Path: []string{"lsjson"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: append(with(
			flag("--files-only"), flag("--dirs-only"), flag("--hash"), flag("--no-modtime"), flag("--no-mimetype"),
			flag("--stat"), repeated("--hash-type")), listing...)},
		{Path: []string{"cat"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: append(with(
			value("--head"), value("--tail"), value("--offset"), value("--count")), filters...)},
		{Path: []string{"size"}, Effect: cli.Read, Args: 1, ArgKinds: in, Flags: append(with(flag("--json")), filters...)},
		{Path: []string{"listremotes"}, Effect: cli.Read, Flags: with(flag("--long"))},
		// Write: copy and copyto without --ignore-existing are raised to
		// destructive (Refine).
		{Path: []string{"copy"}, Effect: cli.Write, Args: 2, ArgKinds: fromInTo, Flags: transfer},
		{Path: []string{"copyto"}, Effect: cli.Write, Args: 2, ArgKinds: fromInTo, Flags: transfer},
		{Path: []string{"mkdir"}, Effect: cli.Write, Args: 1, ArgKinds: out, Flags: with(dryRun)},
		// Destructive.
		{Path: []string{"sync"}, Effect: cli.Destructive, Args: 2, ArgKinds: fromInTo, Flags: transfer},
		{Path: []string{"move"}, Effect: cli.Destructive, Args: 2, ArgKinds: fromInTo, Flags: transfer},
		{Path: []string{"moveto"}, Effect: cli.Destructive, Args: 2, ArgKinds: fromInTo, Flags: transfer},
		{Path: []string{"delete"}, Effect: cli.Destructive, Args: 1, ArgKinds: out, Flags: append(with(
			dryRun, verbose, flag("--rmdirs")), filters...)},
		{Path: []string{"deletefile"}, Effect: cli.Destructive, Args: 1, ArgKinds: out, Flags: with(dryRun)},
		{Path: []string{"purge"}, Effect: cli.Destructive, Args: 1, ArgKinds: out, Flags: with(dryRun)},
		{Path: []string{"rmdir"}, Effect: cli.Destructive, Args: 1, ArgKinds: out, Flags: with(dryRun)},
		{Path: []string{"rmdirs"}, Effect: cli.Destructive, Args: 1, ArgKinds: out, Flags: with(dryRun, flag("--leave-root"))},
	}
}

// forbidden are the subcommands refused with their own code: rclone's
// configuration and secrets, serving and mounting, the remote control,
// backend commands, updates, public links, and what is out of the scope.
func forbidden() [][]string {
	var out [][]string
	for _, c := range []string{"config", "authorize", "obscure", "reveal", "serve", "mount", "nfsmount",
		"rcd", "rc", "backend", "selfupdate", "link", "bisync", "dedupe", "cleanup", "copyurl", "rcat", "gendocs"} {
		out = append(out, []string{c})
	}
	return out
}

// remote is the Remote hook, on this system.
func remote(arg string) (string, bool) { return classify(arg, runtime.GOOS == "windows") }

// classify tells a remote location from a local path, as rclone does,
// leaning towards remote: a ":" before any "/" (or "\" on Windows) names a
// remote, except a one-letter drive on Windows ("C:\x"). The remote of
// ":backend:path" keeps its leading ":", so Refine sees it is inline.
func classify(arg string, windows bool) (string, bool) {
	name, inline := arg, false
	if strings.HasPrefix(arg, ":") {
		name, inline = arg[1:], true
	}
	i := strings.IndexByte(name, ':')
	if i < 0 && !inline {
		return "", false
	}
	if i >= 0 {
		name = name[:i]
	}
	seps := "/"
	if windows {
		seps = `/\`
	}
	if strings.ContainsAny(name, seps) {
		return "", false
	}
	if inline {
		return ":" + name, true
	}
	if windows && len(name) == 1 && (name[0] >= 'a' && name[0] <= 'z' || name[0] >= 'A' && name[0] <= 'Z') {
		return "", false
	}
	return name, true
}

// gitExcludes keep rclone from writing a git folder, or a ".git" file, at
// any depth of a local destination (ADR 0078's ".git" rule, which fsguard
// checks on the destination's root only). rclone does not apply its rules
// in the order of the command line: every --include first, then every
// --exclude, then every --filter (where "!" clears what came before). So
// with a local destination the model may add excludes only (refine refuses
// localOutRefused), and an exclude never lets a path through. The character
// classes match ".GIT" too, which macOS and Windows open as ".git"; on
// Windows, the 8.3 short name of ".git" (GIT~1) opens it too.
func gitExcludes(windows bool) []string {
	out := []string{
		"--exclude=.[gG][iI][tT]/**",
		"--exclude=**/.[gG][iI][tT]/**",
		"--exclude=.[gG][iI][tT]",
	}
	if windows {
		out = append(out,
			"--exclude=[gG][iI][tT]~*",
			"--exclude=**/[gG][iI][tT]~*",
			"--exclude=[gG][iI][tT]~*/**",
			"--exclude=**/[gG][iI][tT]~*/**",
		)
	}
	return out
}

// localOutRefused are the filter flags refused with a local destination:
// an include passes before the git excludes, a filter may clear them ("!"),
// and a list read from a file escapes both. Those not allowlisted are
// refused before already; they are listed so that allowing one keeps it
// refused here.
var localOutRefused = []string{
	"--include", "--include-from", "--filter", "--filter-from", "--files-from", "--files-from-raw", "--files-from0",
}

// obeysFilters tells, for every subcommand, whether rclone applies the
// filters to it: the git excludes are inserted only where they act. purge,
// rmdir, rmdirs, mkdir and deletefile ignore them (purge removes all; ADR
// 0075), listremotes lists no file.
var obeysFilters = map[string]bool{
	"ls": true, "lsd": true, "lsf": true, "lsjson": true, "cat": true, "size": true, "listremotes": false,
	"copy": true, "copyto": true, "sync": true, "move": true, "moveto": true, "delete": true,
	"mkdir": false, "deletefile": false, "purge": false, "rmdir": false, "rmdirs": false,
}

// ConfigFiles are the rclone.conf files rclone reads before any other, next
// to its program (rclone's makeConfigPath: the folder of os.Executable):
// next to binary and, when binary is a link, next to its target. None for
// "".
func ConfigFiles(binary string) []string {
	if binary == "" {
		return nil
	}
	out := []string{filepath.Join(filepath.Dir(binary), configFile)}
	if target, err := filepath.EvalSymlinks(binary); err == nil {
		if conf := filepath.Join(filepath.Dir(target), configFile); conf != out[0] {
			out = append(out, conf)
		}
	}
	return out
}

const configFile = "rclone.conf"

// StartZones are the protected zones cmd/assistant adds to Kleia's at
// start: the ConfigFiles of rclone, when the locator finds it. A rclone
// found later (a PATH changed) is covered after a restart only; until
// then, refine refuses every call while such a file exists.
func StartZones(locator ports.BinaryLocator) []string {
	path, err := locator.Locate(Profile().Binary)
	if err != nil {
		return nil
	}
	return ConfigFiles(path)
}

// refine refuses a call while a rclone.conf next to the program is not a
// protected zone, raises a copy that may overwrite, keeps rclone out of
// the git folders of a local destination, then checks each remote against
// the settings and against rclone's own configuration, as the probe read
// it.
func refine(call *cli.Call, raw json.RawMessage, guard *fsguard.Guard) error {
	if err := besideBinary(call.Binary, guard); err != nil {
		return err
	}
	details := map[string]string{}
	if call.HasLocalOut() {
		if err := localOutFilters(call); err != nil {
			return err
		}
		if obeysFilters[call.Command.Path[0]] {
			call.Insert(gitExcludes(runtime.GOOS == "windows")...)
		}
	}
	switch call.Command.Path[0] {
	case "copy", "copyto":
		if !call.Has("--ignore-existing") {
			call.Raise(cli.Destructive)
			details["overwrite"] = "yes"
		}
	}
	if len(call.Remotes) > 0 {
		var cfg Config
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &cfg) // the settings were validated against the schema
		}
		types := remoteTypes(call.Probe)
		for _, r := range call.Remotes {
			if err := check(r, cfg.Remotes, types); err != nil {
				return err
			}
		}
		details["remote"] = strings.Join(call.Remotes, ", ")
	}
	if len(details) > 0 {
		call.Details = details
	}
	return nil
}

// besideBinary refuses a call while a rclone.conf next to the program
// exists (or cannot be told missing) and is not a protected zone: rclone
// reads it first, and the model could have read it or written it.
func besideBinary(binary string, guard *fsguard.Guard) error {
	for _, conf := range ConfigFiles(binary) {
		if _, err := os.Lstat(conf); errors.Is(err, fs.ErrNotExist) || guard.Protects(conf) {
			continue
		}
		return cli.Refuse(fmt.Sprintf("rclone would read %s, a configuration next to its program that Kleia does not protect yet: the user restarts Kleia, or removes that file", conf),
			errcode.RcloneConfigBesideBinary, "path", conf)
	}
	return nil
}

// localOutFilters refuses, with a local destination, a filter flag other
// than --exclude.
func localOutFilters(call *cli.Call) error {
	for _, name := range localOutRefused {
		if call.Has(name) {
			return cli.Refuse(fmt.Sprintf("%s is not allowed with a local destination: only --exclude is, since rclone applies an include or a filter before the excludes that keep it out of the git folders", name),
				errcode.CLIFlagNotAllowed, "flag", name)
		}
	}
	return nil
}

// check refuses a remote written inline, one the settings do not allow,
// one rclone does not know, and one of a type that is not cloud storage.
func check(name string, allowed []string, types map[string]string) error {
	switch {
	case strings.HasPrefix(name, ":") || strings.ContainsAny(name, ",{}"):
		return cli.Refuse(fmt.Sprintf("%s defines a remote in the call: name a remote of the settings", name),
			errcode.RcloneInlineRemote, "remote", name)
	case len(allowed) == 0:
		return cli.Refuse(fmt.Sprintf("no rclone remote is allowed: the user adds %s to Allowed remotes in the settings", name),
			errcode.RcloneNoRemote, "remote", name)
	case !slices.Contains(allowed, name):
		return cli.Refuse(fmt.Sprintf("the remote %s is not in the allowed remotes of the settings", name),
			errcode.RcloneRemoteNotAllowed, "remote", name)
	}
	kind, ok := types[name]
	switch {
	case !ok:
		return cli.Refuse(fmt.Sprintf("rclone has no remote named %s", name), errcode.RcloneRemoteUnknown, "remote", name)
	case !allowedTypes[kind]:
		return cli.Refuse(fmt.Sprintf("the remote %s is of the type %s, not a cloud storage Kleia accepts", name, kind),
			errcode.RcloneRemoteTypeNotAllowed, "remote", name, "type", kind)
	}
	return nil
}

// remoteTypes reads "rclone listremotes --long": one "name: type" per
// line, the name padded after its colon.
func remoteTypes(out []byte) map[string]string {
	types := map[string]string{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		name, rest, ok := strings.Cut(string(line), ":")
		fields := strings.Fields(rest)
		if !ok || len(fields) == 0 {
			continue
		}
		types[strings.TrimSpace(name)] = fields[0]
	}
	return types
}

// inspect turns an encrypted configuration, which rclone cannot open
// without asking its password, into a code; the output is not passed on.
func inspect(res ports.ProcessResult) error {
	if res.ExitCode != 0 && (bytes.Contains(res.Stderr, []byte("unable to decrypt configuration")) ||
		bytes.Contains(res.Stderr, []byte("not allowed to ask for password"))) {
		return fmt.Errorf("rclone's configuration is encrypted, and Kleia never gives its password: %w", errcode.New(errcode.RcloneConfigLocked))
	}
	return nil
}
