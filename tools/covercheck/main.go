// Command covercheck enforces a minimum statement coverage on a Go coverage
// profile. It is written in Go rather than shell so that `task test` behaves
// the same on Linux, macOS and Windows.
//
// Usage:
//
//	go run ./tools/covercheck -profile coverage/go.out -min 85
//
// -profile takes several comma-separated profiles (unit tests and acceptance
// scenarios run apart in CI): a block covered in any of them is covered.
//
// Code that is not product logic (composition root, tooling, test doubles,
// the acceptance harness, generated files) is left out of the total.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/cover"
)

// excludedDirs are module-relative directory prefixes left out of the total.
var excludedDirs = []string{
	"cmd/",
	"tools/",
	"internal/acceptance/",
	"internal/command/commandtest/",
	"internal/ports/llmtest/",
}

// leastCovered is how many packages the report lists, worst first.
const leastCovered = 10

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "covercheck:", err)
		os.Exit(1)
	}
}

// errBelowMinimum is returned when the total is under the required minimum.
var errBelowMinimum = errors.New("coverage below minimum")

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("covercheck", flag.ContinueOnError)
	profile := fs.String("profile", "coverage/go.out", "Go coverage profiles, comma-separated")
	minimum := fs.Float64("min", 0, "minimum total statement coverage, in percent")
	root := fs.String("root", ".", "module root (holds go.mod)")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}

	module, err := modulePath(filepath.Join(*root, "go.mod"))
	if err != nil {
		return err
	}
	profiles, err := parseProfiles(strings.Split(*profile, ","))
	if err != nil {
		return fmt.Errorf("parse profile: %w", err)
	}

	report := summarize(profiles, module, *root)
	report.write(out)

	if report.percent() < *minimum {
		return fmt.Errorf("%w: %.1f%% < %.1f%%", errBelowMinimum, report.percent(), *minimum)
	}
	fmt.Fprintf(out, "ok: %.1f%% >= %.1f%%\n", report.percent(), *minimum)
	return nil
}

// parseProfiles reads several profiles of the same mode as one: the parser
// merges the blocks they share, adding up their counts.
func parseProfiles(paths []string) ([]*cover.Profile, error) {
	var all bytes.Buffer
	mode := ""
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // profiles named on the command line
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		first, rest, _ := bytes.Cut(data, []byte("\n"))
		switch {
		case mode == "":
			mode = string(first)
			all.Write(first)
			all.WriteByte('\n')
		case string(first) != mode:
			return nil, fmt.Errorf("%s: %q, want %q", path, first, mode)
		}
		all.Write(rest)
		if len(rest) > 0 && rest[len(rest)-1] != '\n' {
			all.WriteByte('\n')
		}
	}
	profiles, err := cover.ParseProfilesFromReader(&all)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	return profiles, nil
}

// counts holds statement counts for a package or the whole module.
type counts struct {
	covered, total int
}

func (c counts) percent() float64 {
	if c.total == 0 {
		return 100
	}
	return 100 * float64(c.covered) / float64(c.total)
}

type report struct {
	counts
	packages map[string]counts
}

// summarize sums the statements of the kept files. cover.ParseProfiles has
// already merged the duplicate blocks that -coverpkg emits per test binary.
func summarize(profiles []*cover.Profile, module, root string) report {
	r := report{packages: map[string]counts{}}
	for _, p := range profiles {
		rel := strings.TrimPrefix(p.FileName, module+"/")
		if excluded(rel) || generated(filepath.Join(root, filepath.FromSlash(rel))) {
			continue
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		c := r.packages[pkg]
		for _, b := range p.Blocks {
			c.total += b.NumStmt
			if b.Count > 0 {
				c.covered += b.NumStmt
			}
		}
		r.packages[pkg] = c
	}
	for _, c := range r.packages {
		r.covered += c.covered
		r.total += c.total
	}
	return r
}

func (r report) write(out io.Writer) {
	names := make([]string, 0, len(r.packages))
	for name := range r.packages {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		pi, pj := r.packages[names[i]].percent(), r.packages[names[j]].percent()
		if pi != pj {
			return pi < pj
		}
		return names[i] < names[j]
	})
	if len(names) > leastCovered {
		names = names[:leastCovered]
	}
	fmt.Fprintln(out, "least covered packages:")
	for _, name := range names {
		c := r.packages[name]
		fmt.Fprintf(out, "  %5.1f%%  %s (%d/%d)\n", c.percent(), name, c.covered, c.total)
	}
	fmt.Fprintf(out, "total: %.1f%% (%d/%d statements)\n", r.percent(), r.covered, r.total)
}

func excluded(rel string) bool {
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	for _, dir := range excludedDirs {
		if strings.HasPrefix(rel, dir) {
			return true
		}
	}
	return false
}

// generated reports whether the file carries the standard
// "// Code generated ... DO NOT EDIT." header before its package clause.
func generated(path string) bool {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
			return true
		}
		if strings.HasPrefix(line, "package ") {
			return false
		}
	}
	return false
}

func modulePath(goMod string) (string, error) {
	data, err := os.ReadFile(filepath.Clean(goMod))
	if err != nil {
		return "", fmt.Errorf("read go.mod: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", errors.New("no module line in " + goMod)
}
