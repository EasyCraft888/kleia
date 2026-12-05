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
func (effect Effect) String() string {
	switch effect {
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
)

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
	// ArgKind is what the positional arguments hold.
	ArgKind Kind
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
	// Forbidden are subcommands refused with their own code
	// (cli.forbidden_command), even if a Command matched: "auth", "secret".
	Forbidden [][]string
	// ConfigSchema and DefaultConfig are the module's settings (ADR 0009);
	// empty: none.
	ConfigSchema  json.RawMessage
	DefaultConfig json.RawMessage
	// Refine checks what the format cannot say (an allowlist of the
	// settings, a method), and may raise the call's Effect or add Details
	// for the approval window. It never runs the program. Nil: nothing.
	Refine func(call *Call, config json.RawMessage) error
	// Inspect reads a finished run and may turn it into a failure (gh's
	// "not signed in"); the output is then not passed on. Nil: every run
	// is a result.
	Inspect func(result ports.ProcessResult) error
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
	// Dir is the working directory, checked.
	Dir string
	// Details are shown in the approval window next to the command line.
	Details map[string]string
	// Env are variables Refine sets for this call ("NAME=value"), after the
	// profile's FixedEnv: gh's host, read from the settings.
	Env []string
}

// Has tells whether a flag was given, by its canonical name.
func (call *Call) Has(flag string) bool {
	_, ok := call.Flags[flag]
	return ok
}

// Raise raises the call's class to effect; it never lowers it.
func (call *Call) Raise(effect Effect) {
	if effect > call.Effect {
		call.Effect = effect
	}
}

// resolvePath checks a path argument and returns the absolute path the
// program receives.
type resolvePath func(path string, kind Kind) (string, error)

// match parses argv against the profile. Every refusal is a coded error.
func (profile *Profile) match(argv []string, resolve resolvePath) (*Call, error) {
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return nil, refuse("an argument holds a NUL character", errcode.CLIFlagValue, "flag", "")
		}
	}
	for _, forbidden := range profile.Forbidden {
		if hasPrefix(argv, forbidden) {
			return nil, refuse(fmt.Sprintf("%s %s is not allowed", profile.Binary, strings.Join(forbidden, " ")),
				errcode.CLIForbiddenCommand, "command", profile.Binary+" "+strings.Join(forbidden, " "))
		}
	}
	matched := profile.command(argv)
	if matched == nil {
		shown := profile.Binary
		if len(argv) > 0 {
			shown += " " + argv[0]
		}
		return nil, refuse(fmt.Sprintf("%s is not an allowed command; allowed: %s", shown, strings.Join(profile.commandNames(0), ", ")),
			errcode.CLIUnknownCommand, "command", shown)
	}
	call := &Call{Command: matched, Effect: matched.Effect, Flags: map[string][]string{}}
	call.Argv = append(call.Argv, matched.Path...)
	call.Argv = append(call.Argv, profile.FixedArgs...)
	rest := argv[len(matched.Path):]
	positional := false
	for i := 0; i < len(rest); i++ {
		token := rest[i]
		switch {
		case positional || token == "-" || !strings.HasPrefix(token, "-"):
			if err := call.positional(matched, token, resolve); err != nil {
				return nil, err
			}
		case token == "--":
			if !matched.DashDash {
				return nil, refuse(`"--" is not allowed here`, errcode.CLIFlagNotAllowed, "flag", "--")
			}
			positional = true
			call.Argv = append(call.Argv, token)
		default:
			used, err := call.flag(matched, token, rest[i+1:], resolve)
			if err != nil {
				return nil, err
			}
			i += used
		}
	}
	return call, nil
}

func (call *Call) positional(matched *Command, token string, resolve resolvePath) error {
	if matched.Args >= 0 && len(call.Args) >= matched.Args {
		return refuse(fmt.Sprintf("too many arguments: at most %d", matched.Args), errcode.CLITooManyArguments, "max", fmt.Sprint(matched.Args))
	}
	value := token
	if matched.ArgKind != Plain && token != "-" {
		var err error
		if value, err = resolve(token, matched.ArgKind); err != nil {
			return err
		}
	}
	call.Args = append(call.Args, value)
	call.Argv = append(call.Argv, value)
	return nil
}

// flag reads one flag and its value; it returns how many of the following
// tokens it consumed.
func (call *Call) flag(matched *Command, token string, next []string, resolve resolvePath) (int, error) {
	name, value, inline := strings.Cut(token, "=")
	declared := matched.flagNamed(name)
	if declared == nil {
		return 0, refuse(fmt.Sprintf("the flag %s is not allowed for this command", name), errcode.CLIFlagNotAllowed, "flag", name)
	}
	canonical := declared.Names[0]
	if _, seen := call.Flags[canonical]; seen && !declared.Repeat {
		return 0, refuse(fmt.Sprintf("the flag %s is given twice", name), errcode.CLIFlagValue, "flag", name)
	}
	used := 0
	switch {
	case !declared.Value && inline:
		return 0, refuse(fmt.Sprintf("the flag %s takes no value", name), errcode.CLIFlagValue, "flag", name)
	case !declared.Value:
		value = ""
	case !inline:
		// A value that looks like a flag is refused: "--output --lua-filter=x"
		// would smuggle a flag past the allowlist. "--flag=-v" says it.
		if len(next) == 0 || strings.HasPrefix(next[0], "-") && next[0] != "-" {
			return 0, refuse(fmt.Sprintf("the flag %s needs a value", name), errcode.CLIFlagValue, "flag", name)
		}
		value, used = next[0], 1
	}
	if len(declared.Values) > 0 && !slices.Contains(declared.Values, value) {
		return 0, refuse(fmt.Sprintf("the value %q of %s is not allowed; allowed: %s", value, name, strings.Join(declared.Values, ", ")),
			errcode.CLIFlagValue, "flag", name)
	}
	if declared.Value && declared.Kind != Plain && value != "-" {
		var err error
		if value, err = resolve(value, declared.Kind); err != nil {
			return 0, err
		}
	}
	call.Flags[canonical] = append(call.Flags[canonical], value)
	call.Raise(declared.Effect)
	switch {
	case !declared.Value:
		call.Argv = append(call.Argv, name)
	case inline:
		call.Argv = append(call.Argv, name+"="+value)
	default:
		call.Argv = append(call.Argv, name, value)
	}
	return used, nil
}

// command is the subcommand with the longest path that argv starts with.
func (profile *Profile) command(argv []string) *Command {
	var best *Command
	for i := range profile.Commands {
		candidate := &profile.Commands[i]
		if hasPrefix(argv, candidate.Path) && (best == nil || len(candidate.Path) > len(best.Path)) {
			best = candidate
		}
	}
	return best
}

func (subcommand *Command) flagNamed(name string) *Flag {
	for i := range subcommand.Flags {
		if slices.Contains(subcommand.Flags[i].Names, name) {
			return &subcommand.Flags[i]
		}
	}
	return nil
}

// commandNames lists the subcommands of a class (0: all), as "pr list".
func (profile *Profile) commandNames(class Effect) []string {
	var out []string
	for _, subcommand := range profile.Commands {
		if class == 0 || subcommand.Effect == class {
			name := strings.Join(subcommand.Path, " ")
			if name == "" {
				name = profile.Binary
			}
			out = append(out, name)
		}
	}
	return out
}

// flagNames lists the flags that raise a call to a class.
func (profile *Profile) flagNames(class Effect) []string {
	var out []string
	for _, subcommand := range profile.Commands {
		for _, declared := range subcommand.Flags {
			if declared.Effect == class && !slices.Contains(out, declared.Names[0]) {
				out = append(out, declared.Names[0])
			}
		}
	}
	return out
}

func hasPrefix(argv, prefix []string) bool {
	if len(prefix) > len(argv) {
		return false
	}
	for i, part := range prefix {
		if argv[i] != part {
			return false
		}
	}
	return true
}
