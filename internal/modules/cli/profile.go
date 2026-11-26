// Package cli is the allowlisted CLI runner (E13-1, ADR 0053): the tools
// that run an installed program (gh, pandoc…) for the agent.
//
// A program is described by a Profile: its binary, the subcommands allowed
// with their flags, and an effect class per subcommand (read, write,
// destructive). The model passes an argv array, never a command line; the
// argv is matched against the profile token by token, every path goes
// through fsguard, and the program is run directly, without a shell
// (ports.ProcessRunner). Each effect class of a profile is a tool of its
// own, "<profile>.read", "<profile>.write", "<profile>.destructive", so the
// class reaches the validation policy through the Command (ADR 0005): a
// read runs on its own, a write asks, a destructive call asks every time.
package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/ports"
)

// Effect is the effect class of a call. The zero value is invalid.
type Effect int

// Effect classes, from the mildest. A call's class is the highest of its
// subcommand's and of its flags'.
const (
	_ Effect = iota
	// Read changes nothing (it may still reach the network: gh pr list).
	Read
	// Write creates or changes something (a file, an issue).
	Write
	// Destructive removes or closes something, or cannot be undone.
	Destructive
)

// Effects lists the classes, mildest first.
func Effects() []Effect { return []Effect{Read, Write, Destructive} }

// String is the class's name, and the suffix of its tool.
func (e Effect) String() string {
	switch e {
	case Read:
		return "read"
	case Write:
		return "write"
	case Destructive:
		return "destructive"
	default:
		return "invalid"
	}
}

// Kind is what an argument holds.
type Kind int

// Kinds of argument. A path is checked by fsguard and passed to the program
// as an absolute path, resolved against the working directory.
const (
	// Plain is any text, passed as it is.
	Plain Kind = iota
	// PathIn is a file or a folder the program reads.
	PathIn
	// PathOut is a file or a folder the program writes.
	PathOut
	// LocationIn is a remote location or a local tree the program reads
	// (rclone's source). The profile's Remote hook tells them apart: a
	// remote is passed as it is and recorded in Call.Remotes for Refine; a
	// local one is checked by fsguard like a tree, refused when it is in a
	// protected zone or holds one, and passed absolute.
	LocationIn
	// LocationOut is a remote location or a local path the program writes
	// (rclone's destination); a local one is checked for writing, and
	// walked: it must hold no link nor irregular file (checkLinks).
	LocationOut
)

// location tells whether a kind is a location, remote or local.
func (k Kind) location() bool { return k == LocationIn || k == LocationOut }

// access is the fsguard access a local path of the kind is checked for. A
// LocationIn is a tree the program walks: it is checked for writing too,
// which refuses a folder holding a protected zone.
func (k Kind) access() fsguard.Access {
	if k == PathIn {
		return fsguard.Read
	}
	return fsguard.Write
}

// Flag is an option a subcommand accepts.
type Flag struct {
	// Names are its spellings, long and short ("--repo", "-R"). The first
	// one is its canonical name, in Call.Flags.
	Names []string
	// Value: the flag takes a value, as "--repo x" or "--repo=x". Without a
	// value it is a switch; "--web=true" is refused.
	Value bool
	// Kind is what the value holds.
	Kind Kind
	// Values, when not empty, are the only values allowed.
	Values []string
	// Effect raises the call's class when the flag is present (pandoc's
	// "--output" writes a file). Zero: no change.
	Effect Effect
	// Repeat: the flag may be given more than once.
	Repeat bool
}

// Command is a subcommand of the program and what it accepts.
type Command struct {
	// Path is the subcommand ("pr", "list"); empty for a program without
	// subcommands (pandoc).
	Path []string
	// Effect is the subcommand's class.
	Effect Effect
	// Flags are the options allowed after the subcommand.
	Flags []Flag
	// Args is the most positional arguments; negative: any number.
	Args int
	// ArgKinds are what the positional arguments hold, one per position;
	// the last one repeats. Empty: Plain.
	ArgKinds []Kind
	// DashDash allows "--": what follows is positional, never a flag.
	// Refused otherwise.
	DashDash bool
}

// Profile describes an allowlisted program.
type Profile struct {
	// ID prefixes the tools and names the module ("gh" → gh.read).
	ID string
	// Binary is the program's name, looked up by ports.BinaryLocator.
	Binary string
	// Description tells the model what the program does; the tool adds the
	// subcommands of its class.
	Description string
	// Env lists the variables of Kleia's environment passed on to the
	// program, by name; nothing else is.
	Env []string
	// FixedEnv are variables always set ("NAME=value"), after Env: they
	// turn off prompts, pagers and colours.
	FixedEnv []string
	// FixedArgs are passed first, before the model's argv (pandoc's
	// --sandbox); they are shown in the approval window.
	FixedArgs []string
	// Timeout is the longest a call runs; zero: the core's.
	Timeout time.Duration
	// MaxOutput caps each output kept; zero: ports.DefaultMaxOutput.
	MaxOutput int
	// Commands are the allowed subcommands.
	Commands []Command
	// Remote tells whether a location argument names a remote, and which
	// one ("gdrive:Board" → "gdrive"). Required by a profile whose commands
	// take a Location kind (Check); nil: every location is local.
	Remote func(arg string) (remote string, ok bool)
	// Probe is a fixed argv, never the model's, run after the match and
	// before Refine when the call names a remote (rclone's "listremotes
	// --long"), with the profile's FixedArgs after it and its environment,
	// for 30 s at most (its timeout when shorter). Its standard output goes to Call.Probe, for Refine only:
	// it never reaches the model nor the approval window. Empty: none.
	Probe []string
	// ProbeFailed is the code of a probe that cannot run or exits with a
	// status other than zero, unless Inspect gives one; empty:
	// cli.process_failed.
	ProbeFailed errcode.Code
	// Forbidden are subcommands refused with their own code
	// (cli.forbidden_command), even if a Command matched: "auth", "secret".
	Forbidden [][]string
	// ConfigSchema and DefaultConfig are the module's settings (ADR 0009);
	// empty: none.
	ConfigSchema  json.RawMessage
	DefaultConfig json.RawMessage
	// Refine checks what the format cannot say (an allowlist of the
	// settings, a method, the repository a folder belongs to), and may raise
	// the call's Effect, rewrite its Argv or add Details for the approval
	// window. It receives the guard of the call's allowed folders, to check
	// a path it finds itself; it may read files. It does not run the
	// program itself: what it needs of the program is the Probe's output,
	// run by the runner before it. Nil: nothing.
	Refine func(call *Call, config json.RawMessage, guard *fsguard.Guard) error
	// Inspect reads a finished run, the probe's included, and may turn it
	// into a failure (gh's "not signed in"); the output is then not passed
	// on. Nil: every run is a result.
	Inspect func(res ports.ProcessResult) error
}

// Call is an argv matched against its profile.
type Call struct {
	// Command is the subcommand that matched.
	Command *Command
	// Effect is the call's class: the subcommand's, raised by its flags and
	// by Refine.
	Effect Effect
	// Argv is what the program receives: the model's argv with every path
	// made absolute.
	Argv []string
	// Flags are the values of the flags given, by canonical name ("" for a
	// switch), in order.
	Flags map[string][]string
	// Args are the positional arguments, paths made absolute.
	Args []string
	// Remotes are the remotes the location arguments name, each once, in
	// order.
	Remotes []string
	// Locals are the location arguments that are local, checked and made
	// absolute, in order, with their kind.
	Locals []Local
	// Probe is the standard output of the profile's Probe; nil when none
	// ran. Never shown to the model nor in Details.
	Probe []byte
	// Dir is the working directory, checked.
	Dir string
	// Binary is the program's path, as the locator found it; "" when it
	// is not found.
	Binary string
	// Details are shown in the approval window next to the command line.
	Details map[string]string
	// head is where the model's arguments start in Argv.
	head int
}

// Local is a local location argument: its absolute path and its kind.
type Local struct {
	Path string
	Kind Kind
}

// HasLocalOut tells whether a destination of the call is local.
func (c *Call) HasLocalOut() bool {
	for _, l := range c.Locals {
		if l.Kind == LocationOut {
			return true
		}
	}
	return false
}

// Insert puts fixed arguments right after the subcommand and the profile's
// FixedArgs, before the model's: a Refine's own options, which come first.
// The position decides nothing for a program that orders its options
// itself (rclone applies every --include before every --exclude).
func (c *Call) Insert(args ...string) {
	at := c.head
	c.Argv = append(c.Argv[:at:at], append(append([]string{}, args...), c.Argv[at:]...)...)
	c.head += len(args)
}

// Has tells whether a flag was given, by its canonical name.
func (c *Call) Has(flag string) bool {
	_, ok := c.Flags[flag]
	return ok
}

// Raise raises the call's class to e; it never lowers it.
func (c *Call) Raise(e Effect) {
	if e > c.Effect {
		c.Effect = e
	}
}

// resolvePath checks a path argument and returns the absolute path the
// program receives.
type resolvePath func(path string, kind Kind) (string, error)

// match parses argv against the profile. Every refusal is a coded error.
func (p *Profile) match(argv []string, resolve resolvePath) (*Call, error) {
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return nil, refuse("an argument holds a NUL character", errcode.CLIFlagValue, "flag", "")
		}
	}
	for _, f := range p.Forbidden {
		if hasPrefix(argv, f) {
			return nil, refuse(fmt.Sprintf("%s %s is not allowed", p.Binary, strings.Join(f, " ")),
				errcode.CLIForbiddenCommand, "command", p.Binary+" "+strings.Join(f, " "))
		}
	}
	cmd := p.command(argv)
	if cmd == nil {
		shown := p.Binary
		if len(argv) > 0 {
			shown += " " + argv[0]
		}
		return nil, refuse(fmt.Sprintf("%s is not an allowed command; allowed: %s", shown, strings.Join(p.commandNames(0), ", ")),
			errcode.CLIUnknownCommand, "command", shown)
	}
	call := &Call{Command: cmd, Effect: cmd.Effect, Flags: map[string][]string{}}
	call.Argv = append(call.Argv, cmd.Path...)
	call.Argv = append(call.Argv, p.FixedArgs...)
	call.head = len(call.Argv)
	rest := argv[len(cmd.Path):]
	positional := false
	for i := 0; i < len(rest); i++ {
		tok := rest[i]
		switch {
		case positional || tok == "-" || !strings.HasPrefix(tok, "-"):
			if err := call.positional(p, cmd, tok, resolve); err != nil {
				return nil, err
			}
		case tok == "--":
			if !cmd.DashDash {
				return nil, refuse(`"--" is not allowed here`, errcode.CLIFlagNotAllowed, "flag", "--")
			}
			positional = true
			call.Argv = append(call.Argv, tok)
		default:
			used, err := call.flag(cmd, tok, rest[i+1:], resolve)
			if err != nil {
				return nil, err
			}
			i += used
		}
	}
	return call, nil
}

func (c *Call) positional(p *Profile, cmd *Command, tok string, resolve resolvePath) error {
	if cmd.Args >= 0 && len(c.Args) >= cmd.Args {
		return refuse(fmt.Sprintf("too many arguments: at most %d", cmd.Args), errcode.CLITooManyArguments, "max", fmt.Sprint(cmd.Args))
	}
	kind := cmd.argKind(len(c.Args))
	value := tok
	switch {
	case kind.location():
		if remote, ok := p.remote(tok); ok {
			if !slices.Contains(c.Remotes, remote) {
				c.Remotes = append(c.Remotes, remote)
			}
			break
		}
		// A local location is a path, "-" included: rclone has no stdin
		// location outside rcat, which is not allowed.
		var err error
		if value, err = resolve(tok, kind); err != nil {
			return err
		}
		c.Locals = append(c.Locals, Local{Path: value, Kind: kind})
	case kind != Plain && tok != "-":
		var err error
		if value, err = resolve(tok, kind); err != nil {
			return err
		}
	}
	c.Args = append(c.Args, value)
	c.Argv = append(c.Argv, value)
	return nil
}

// argKind is the kind of the positional argument at index i.
func (c *Command) argKind(i int) Kind {
	switch {
	case len(c.ArgKinds) == 0:
		return Plain
	case i < len(c.ArgKinds):
		return c.ArgKinds[i]
	default:
		return c.ArgKinds[len(c.ArgKinds)-1]
	}
}

// remote is the profile's Remote hook; without one, nothing is a remote.
func (p *Profile) remote(arg string) (string, bool) {
	if p.Remote == nil {
		return "", false
	}
	return p.Remote(arg)
}

// Check tells whether a profile is well formed: a command that takes a
// Location kind needs the Remote hook, and a flag never takes one. Each
// profile's unit test calls it.
func Check(p Profile) error {
	for _, c := range p.Commands {
		for _, f := range c.Flags {
			if f.Kind.location() {
				return fmt.Errorf("cli: the flag %s of %s takes a location: only a positional argument may", f.Names[0], p.ID)
			}
		}
		if p.Remote != nil {
			continue
		}
		for _, k := range c.ArgKinds {
			if k.location() {
				return fmt.Errorf("cli: %s %s takes a location, and the profile has no Remote hook", p.ID, strings.Join(c.Path, " "))
			}
		}
	}
	return nil
}

// flag reads one flag and its value; it returns how many of the following
// tokens it consumed.
func (c *Call) flag(cmd *Command, tok string, next []string, resolve resolvePath) (int, error) {
	name, value, inline := strings.Cut(tok, "=")
	f := cmd.flagNamed(name)
	if f == nil {
		return 0, refuse(fmt.Sprintf("the flag %s is not allowed for this command", name), errcode.CLIFlagNotAllowed, "flag", name)
	}
	canonical := f.Names[0]
	if _, seen := c.Flags[canonical]; seen && !f.Repeat {
		return 0, refuse(fmt.Sprintf("the flag %s is given twice", name), errcode.CLIFlagValue, "flag", name)
	}
	used := 0
	switch {
	case !f.Value && inline:
		return 0, refuse(fmt.Sprintf("the flag %s takes no value", name), errcode.CLIFlagValue, "flag", name)
	case !f.Value:
		value = ""
	case !inline:
		// A value that looks like a flag is refused: "--output --lua-filter=x"
		// would smuggle a flag past the allowlist. "--flag=-v" says it.
		if len(next) == 0 || strings.HasPrefix(next[0], "-") && next[0] != "-" {
			return 0, refuse(fmt.Sprintf("the flag %s needs a value", name), errcode.CLIFlagValue, "flag", name)
		}
		value, used = next[0], 1
	}
	if len(f.Values) > 0 && !slices.Contains(f.Values, value) {
		return 0, refuse(fmt.Sprintf("the value %q of %s is not allowed; allowed: %s", value, name, strings.Join(f.Values, ", ")),
			errcode.CLIFlagValue, "flag", name)
	}
	if f.Value && f.Kind != Plain && value != "-" {
		var err error
		if value, err = resolve(value, f.Kind); err != nil {
			return 0, err
		}
	}
	c.Flags[canonical] = append(c.Flags[canonical], value)
	c.Raise(f.Effect)
	switch {
	case !f.Value:
		c.Argv = append(c.Argv, name)
	case inline:
		c.Argv = append(c.Argv, name+"="+value)
	default:
		c.Argv = append(c.Argv, name, value)
	}
	return used, nil
}

// command is the subcommand with the longest path that argv starts with.
func (p *Profile) command(argv []string) *Command {
	var best *Command
	for i := range p.Commands {
		c := &p.Commands[i]
		if hasPrefix(argv, c.Path) && (best == nil || len(c.Path) > len(best.Path)) {
			best = c
		}
	}
	return best
}

func (c *Command) flagNamed(name string) *Flag {
	for i := range c.Flags {
		if slices.Contains(c.Flags[i].Names, name) {
			return &c.Flags[i]
		}
	}
	return nil
}

// commandNames lists the subcommands of a class (0: all), as "pr list".
func (p *Profile) commandNames(class Effect) []string {
	var out []string
	for _, c := range p.Commands {
		if class == 0 || c.Effect == class {
			name := strings.Join(c.Path, " ")
			if name == "" {
				name = p.Binary
			}
			out = append(out, name)
		}
	}
	return out
}

// flagNames lists the flags that raise a call to a class.
func (p *Profile) flagNames(class Effect) []string {
	var out []string
	for _, c := range p.Commands {
		for _, f := range c.Flags {
			if f.Effect == class && !slices.Contains(out, f.Names[0]) {
				out = append(out, f.Names[0])
			}
		}
	}
	return out
}

func hasPrefix(argv, prefix []string) bool {
	if len(prefix) > len(argv) {
		return false
	}
	for i, p := range prefix {
		if argv[i] != p {
			return false
		}
	}
	return true
}
