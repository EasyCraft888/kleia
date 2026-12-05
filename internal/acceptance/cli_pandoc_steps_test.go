package acceptance_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/cucumber/godog"
)

// pandoc profile steps (F16-4): what the fake "pandoc" received, read for
// the reader Kleia gave it and the environment TeX runs with. The tools
// are reached through cli_pandoc_seam_test.go only.
func init() {
	moreCLISteps = append(moreCLISteps, pandocSteps)
}

// pandocReaderFlags are the spellings of pandoc's reader flag.
var pandocReaderFlags = []string{"--from", "-f", "-r", "--read"}

// pandocReader splits an argv into its one reader (the value of --from or
// a synonym) and the rest of the arguments.
func pandocReader(argv []string) (string, []string, error) {
	var readers []string
	rest := make([]string, 0, len(argv))
	for index := 0; index < len(argv); index++ {
		name, value, attached := strings.Cut(argv[index], "=")
		if !slices.Contains(pandocReaderFlags, name) {
			rest = append(rest, argv[index])
			continue
		}
		if !attached {
			if index+1 == len(argv) {
				return "", nil, fmt.Errorf("%s has no value in %q", name, argv)
			}
			index++
			value = argv[index]
		}
		readers = append(readers, value)
	}
	if len(readers) != 1 {
		return "", nil, fmt.Errorf("%d readers in %q, want one", len(readers), argv)
	}
	return readers[0], rest, nil
}

// readerExtensions splits a reader ("markdown-raw_tex+smart") into its
// format and the last state of each extension it names (true: on).
func readerExtensions(reader string) (string, map[string]bool) {
	cut := strings.IndexAny(reader, "+-")
	if cut < 0 {
		return reader, map[string]bool{}
	}
	format, extensions := reader[:cut], map[string]bool{}
	for rest := reader[cut:]; rest != ""; {
		on := rest[0] == '+'
		rest = rest[1:]
		end := strings.IndexAny(rest, "+-")
		if end < 0 {
			end = len(rest)
		}
		extensions[rest[:end]] = on
		rest = rest[end:]
	}
	return format, extensions
}

func pandocSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	step(sc, `^"([^"]*)" ran with (\[.*\]) and a reader of its own$`, func(program, argv string) error {
		return with(func(world *cliWorld) error {
			var want []string
			if err := json.Unmarshal([]byte(argv), &want); err != nil {
				return err
			}
			for index := range want {
				want[index] = world.expand(want[index])
			}
			call, err := world.lastCall(program)
			if err != nil {
				return err
			}
			_, rest, err := pandocReader(call.Args)
			if err != nil {
				return err
			}
			if !slices.Equal(rest, want) {
				return fmt.Errorf("%s ran with %q, want %q and a reader", program, call.Args, want)
			}
			return nil
		})
	})
	step(sc, `^pandoc read the input as "([^"]*)" with "([^"]*)" turned off$`, func(format, names string) error {
		return with(func(world *cliWorld) error {
			call, err := world.lastCall("pandoc")
			if err != nil {
				return err
			}
			reader, _, err := pandocReader(call.Args)
			if err != nil {
				return err
			}
			got, extensions := readerExtensions(reader)
			if got != format {
				return fmt.Errorf("pandoc read %q as %q, want %q", reader, got, format)
			}
			for _, name := range strings.Split(names, ",") {
				name = strings.TrimSpace(name)
				if on, named := extensions[name]; !named || on {
					return fmt.Errorf("the reader %q does not turn %s off", reader, name)
				}
			}
			return nil
		})
	})
	step(sc, `^"([^"]*)" saw the variable "([^"]*)", and no other value of it$`, func(program, variable string) error {
		return with(func(world *cliWorld) error {
			call, err := world.lastCall(program)
			if err != nil {
				return err
			}
			name, _, _ := strings.Cut(variable, "=")
			var values []string
			for _, seen := range call.Env {
				if strings.HasPrefix(seen, name+"=") {
					values = append(values, seen)
				}
			}
			if !slices.Equal(values, []string{variable}) {
				return fmt.Errorf("%s saw %q, want %s only", program, values, variable)
			}
			return nil
		})
	})
}
