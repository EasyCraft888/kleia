package acceptance_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/cli/clitest"
)

// DuckDB steps (E13-8): the tool duckdb.query wired as the composition root
// wires it (duckdb_seam_test.go), on the real runner and locator, over the
// fake duckdb of clitest. The fake answers "--version", fails a LOAD excel
// when the extension is missing, and prints a canned result: the scenarios
// check the argv Kleia builds and what the model reads, never DuckDB itself
// (internal/modules/duckdb's real-binary tests do).

// duckdbQueryTool is the tool's name.
const duckdbQueryTool = "duckdb.query"

// duckdbOn turns the module on and checks its tools can be built.
func (w *cliWorld) duckdbOn() error {
	if _, _, err := duckdbTools(w.deps()); err != nil {
		return err
	}
	w.config[duckdbModuleID] = json.RawMessage(`{}`)
	w.duckdb = true
	return nil
}

// query has the model call duckdb.query with this SQL over these files.
func (w *cliWorld) query(sql, list, dir string) error {
	if !w.duckdb {
		return errors.New("the duckdb module is off")
	}
	// Built for this call: the protected zones are the scenario's.
	handlers, defaults, err := duckdbTools(w.deps())
	if err != nil {
		return err
	}
	extra, extraDefaults := w.extra, w.extraDefaults
	w.extra = append(slices.Clone(extra), handlers...)
	w.extraDefaults = append(slices.Clone(extraDefaults), defaults...)
	defer func() { w.extra, w.extraDefaults = extra, extraDefaults }()
	var paths []string
	if err := json.Unmarshal([]byte(list), &paths); err != nil {
		return fmt.Errorf("files %s: %w", list, err)
	}
	for i := range paths {
		paths[i] = w.expand(paths[i])
	}
	in := map[string]any{"sql": w.expand(sql), "files": paths}
	if dir != "" {
		in["cwd"] = w.expand(dir)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return w.run(duckdbQueryTool, raw)
}

// duckdbQueryCall is the last run of the fake that was not a version check.
func (w *cliWorld) duckdbQueryCall() (clitest.Call, error) {
	calls, err := w.calls("duckdb")
	if err != nil {
		return clitest.Call{}, err
	}
	for i := len(calls) - 1; i >= 0; i-- {
		if !isVersionCheck(calls[i]) {
			return calls[i], nil
		}
	}
	return clitest.Call{}, errors.New("duckdb never ran a query")
}

// isVersionCheck tells a version check: --version, after an empty init
// file that keeps ~/.duckdbrc out.
func isVersionCheck(c clitest.Call) bool {
	a := c.Args
	return len(a) == 1 && a[0] == "--version" || len(a) == 3 && a[0] == "-init" && a[2] == "--version"
}

// callTemp stands, in an expected prelude, for the call's temporary
// folder: the folder of its init file.
var callTemp = regexp.MustCompile(`<call temp>((?:/[\w.\-]+)*)`)

// duckdbArgv checks the shape Kleia gives every query: -bail -csv -init
// <file> -cmd <prelude> -c <query>, nothing else (no database: in memory).
func duckdbArgv(c clitest.Call) (initFile, prelude, query string, err error) {
	a := c.Args
	if len(a) != 8 || a[0] != "-bail" || a[1] != "-csv" || a[2] != "-init" || a[4] != "-cmd" || a[6] != "-c" {
		return "", "", "", fmt.Errorf("duckdb ran with %q, want [-bail -csv -init <file> -cmd <prelude> -c <query>]", a)
	}
	return a[3], a[5], a[7], nil
}

// sqlSpace is the spacing a statement of the prelude may vary in.
var sqlSpace = regexp.MustCompile(`\s*([=,\[\]])\s*`)

// statements are the statements of a prelude, in order, their spacing
// normalized.
func statements(prelude string) []string {
	var out []string
	for _, s := range strings.Split(prelude, ";") {
		s = strings.Join(strings.Fields(s), " ")
		if s = sqlSpace.ReplaceAllString(s, "$1"); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func duckdbSteps(sc *godog.ScenarioContext, with func(func(*cliWorld) error) error) {
	sc.Step(`^the duckdb module is on$`, func() error {
		return with(func(w *cliWorld) error { return w.duckdbOn() })
	})
	sc.Step(`^DuckDB answers:$`, func(body *godog.DocString) error {
		return with(func(w *cliWorld) error {
			return os.WriteFile(filepath.Join(w.bin, "duckdb-answer"), []byte(body.Content+"\n"), 0o600)
		})
	})
	sc.Step(`^DuckDB answers a result of (\d+) KiB$`, func(kib int) error {
		return with(func(w *cliWorld) error {
			row := "2026-01,1250.00\n"
			data := strings.Repeat(row, kib<<10/len(row)+1)
			return os.WriteFile(filepath.Join(w.bin, "duckdb-answer"), []byte("month,total\n"+data), 0o600)
		})
	})
	sc.Step(`^the installed DuckDB is version "([^"]*)"$`, func(version string) error {
		return with(func(w *cliWorld) error {
			return os.WriteFile(filepath.Join(w.bin, "duckdb-version"), []byte("v"+version+" 0123456789\n"), 0o600)
		})
	})
	sc.Step(`^the DuckDB extension "excel" is not installed$`, func() error {
		return with(func(w *cliWorld) error { return clitest.Mark(w.bin, "duckdb-no-excel") })
	})
	sc.Step(`^the application keeps its data in "([^"]*)" of the allowed folder$`, func(rel string) error {
		return with(func(w *cliWorld) error {
			p := filepath.Join(w.allowed, filepath.FromSlash(rel))
			if err := os.MkdirAll(p, 0o700); err != nil {
				return err
			}
			w.protected = append(w.protected, p)
			return nil
		})
	})
	sc.Step(`^the model queries "([^"]*)" over (\[.*\])$`, func(sql, list string) error {
		return with(func(w *cliWorld) error { return w.query(sql, list, "") })
	})
	sc.Step(`^the model queries over (\[.*\]):$`, func(list string, sql *godog.DocString) error {
		return with(func(w *cliWorld) error { return w.query(sql.Content, list, "") })
	})
	sc.Step(`^DuckDB ran in memory, stopping at the first error, printing CSV, with an empty init file outside the allowed folder$`, func() error {
		return with(func(w *cliWorld) error {
			c, err := w.duckdbQueryCall()
			if err != nil {
				return err
			}
			initFile, _, _, err := duckdbArgv(c)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(initFile) {
				return fmt.Errorf("init file %q is not absolute", initFile)
			}
			if rel, err := filepath.Rel(w.allowed, initFile); err == nil && !strings.HasPrefix(rel, "..") {
				return fmt.Errorf("init file %q is in the allowed folder", initFile)
			}
			// The call's temporary folder may be gone; if the file is
			// still there, it is empty.
			if info, err := os.Stat(initFile); err == nil && info.Size() != 0 {
				return fmt.Errorf("init file %q holds %d bytes", initFile, info.Size())
			}
			return nil
		})
	})
	sc.Step(`^DuckDB was locked before the query by:$`, func(body *godog.DocString) error {
		return with(func(w *cliWorld) error {
			c, err := w.duckdbQueryCall()
			if err != nil {
				return err
			}
			initFile, prelude, _, err := duckdbArgv(c)
			if err != nil {
				return err
			}
			expected := callTemp.ReplaceAllStringFunc(body.Content, func(m string) string {
				return filepath.Dir(initFile) + filepath.FromSlash(callTemp.FindStringSubmatch(m)[1])
			})
			got := statements(prelude)
			want := statements(strings.ReplaceAll(w.expand(expected), "\n", ";"))
			if strings.Join(got, ";\n") != strings.Join(want, ";\n") {
				return fmt.Errorf("the prelude is\n%s\nwant\n%s", strings.Join(got, ";\n"), strings.Join(want, ";\n"))
			}
			return nil
		})
	})
	sc.Step(`^DuckDB ran the query:$`, func(body *godog.DocString) error {
		return with(func(w *cliWorld) error {
			c, err := w.duckdbQueryCall()
			if err != nil {
				return err
			}
			_, _, query, err := duckdbArgv(c)
			if err != nil {
				return err
			}
			if want := w.expand(body.Content); query != want {
				return fmt.Errorf("the query is %q, want %q", query, want)
			}
			return nil
		})
	})
	sc.Step(`^DuckDB was asked its version once$`, func() error {
		return with(func(w *cliWorld) error {
			calls, err := w.calls("duckdb")
			if err != nil {
				return err
			}
			n := 0
			for _, c := range calls {
				if isVersionCheck(c) {
					n++
				}
			}
			if n != 1 {
				return fmt.Errorf("duckdb was asked its version %d times, want once", n)
			}
			return nil
		})
	})
	sc.Step(`^DuckDB was only asked its version$`, func() error {
		return with(func(w *cliWorld) error {
			calls, err := w.calls("duckdb")
			if err != nil {
				return err
			}
			if len(calls) == 0 {
				return errors.New("duckdb was never asked its version")
			}
			for _, c := range calls {
				if !isVersionCheck(c) {
					return fmt.Errorf("duckdb ran %q", c.Args)
				}
			}
			return nil
		})
	})
	sc.Step(`^the error says the version "([^"]*)" was found, with the minimum it needs$`, func(found string) error {
		return with(func(w *cliWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Error == nil || f.Error.Params["found"] != found || f.Error.Params["min"] == "" {
				return fmt.Errorf("error %s, want found=%s and a min", errText(f.Error), found)
			}
			return nil
		})
	})
	sc.Step(`^the error names the extension "([^"]*)"$`, func(ext string) error {
		return with(func(w *cliWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			if f.Error == nil || f.Error.Params["extension"] != ext {
				return fmt.Errorf("error %s, want the extension %s", errText(f.Error), ext)
			}
			return nil
		})
	})
	sc.Step(`^the model's result ends with "([^"]*)"$`, func(text string) error {
		return with(func(w *cliWorld) error {
			f, err := w.last()
			if err != nil {
				return err
			}
			// What wraps external content may follow the note; no row of
			// the result may.
			i := strings.LastIndex(f.Result, text)
			if i < 0 || strings.Contains(f.Result[i:], "2026-01,") {
				tail := f.Result
				if len(tail) > 200 {
					tail = tail[len(tail)-200:]
				}
				return fmt.Errorf("the result ends with %q, want %q", tail, text)
			}
			if len(f.Result) > 80<<10 {
				return fmt.Errorf("the result is %d bytes, more than the cap", len(f.Result))
			}
			return nil
		})
	})
}
