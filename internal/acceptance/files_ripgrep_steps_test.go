package acceptance_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/modules/cli/clitest"
)

// initFilesRipgrep holds the steps of files.search through ripgrep (E13-9);
// the world is the one of initFiles. Ripgrep is the fake program of
// clitest, installed alone in a folder of the scenario's: it prints what the
// scenario scripted, as rg would, and records its runs.
func initFilesRipgrep(sc *godog.ScenarioContext, world func() *filesWorld) {
	step(sc, `^ripgrep is not installed$`, func() error {
		_, err := world().programs()
		return err
	})
	step(sc, `^ripgrep is installed and finds "([^"]+)" in$`, func(word string, table *godog.Table) error {
		w := world()
		data, err := tableRows(table)
		if err != nil {
			return err
		}
		var out strings.Builder
		for _, row := range data {
			line, err := strconv.Atoi(row["line"])
			if err != nil {
				return fmt.Errorf("line %q: %w", row["line"], err)
			}
			if err := rgMatch(&out, w.scriptedPath(row["file"]), line, row["text"], word); err != nil {
				return err
			}
		}
		return w.installRipgrep(out.String())
	})
	step(sc, `^ripgrep is installed and lists the files$`, func(table *godog.Table) error {
		w := world()
		data, err := tableRows(table)
		if err != nil {
			return err
		}
		var out strings.Builder
		for _, row := range data {
			// rg --files -0: each path ends with NUL.
			out.WriteString(w.scriptedPath(row["file"]) + "\x00")
		}
		return w.installRipgrep(out.String())
	})
	step(sc, `^the application's folders hold the file "([^"]+)"$`, func(rel string) error {
		w := world()
		return writeFile(filepath.Join(w.app.Config, filepath.FromSlash(rel)), "protected")
	})

	step(sc, `^ripgrep searched "Documents"$`, func() error {
		w := world()
		calls, err := clitest.Calls(w.ripgrep)
		if err != nil {
			return err
		}
		for _, c := range calls {
			if c.Name == "rg" && len(c.Args) >= 2 && c.Args[len(c.Args)-2] == "--" && c.Args[len(c.Args)-1] == w.docs {
				return nil
			}
		}
		return fmt.Errorf("ripgrep never searched %s; its runs: %+v", w.docs, calls)
	})
}

// programs creates the scenario's folder of installed programs, empty: the
// files module looks for ripgrep there only.
func (w *filesWorld) programs() (string, error) {
	if w.ripgrep == "" {
		dir := filepath.Join(w.root, "programs")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		w.ripgrep = dir
	}
	return w.ripgrep, nil
}

// installRipgrep installs the fake rg, which prints out on each run.
func (w *filesWorld) installRipgrep(out string) error {
	dir, err := w.programs()
	if err != nil {
		return err
	}
	if err := clitest.Install(dir, "rg"); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "rg.out"), []byte(out), 0o600)
}

// scriptedPath is the absolute path ripgrep reports for a file of the
// scenario: {app}/… in the application's folders, {outside}/… outside the
// allowed folders, anything else in "Documents".
func (w *filesWorld) scriptedPath(file string) string {
	switch {
	case strings.HasPrefix(file, "{app}/"):
		return filepath.Join(w.app.Config, filepath.FromSlash(strings.TrimPrefix(file, "{app}/")))
	case strings.HasPrefix(file, "{outside}/"):
		return filepath.Join(w.outside, filepath.FromSlash(strings.TrimPrefix(file, "{outside}/")))
	default:
		return filepath.Join(w.docs, filepath.FromSlash(file))
	}
}

// rgMatch writes the lines of `rg --json` for one matching line of a file:
// begin, match (with the submatch of word, case-insensitive) and end.
func rgMatch(out *strings.Builder, path string, line int, text, word string) error {
	type textField struct {
		Text string `json:"text"`
	}
	type submatch struct {
		Match textField `json:"match"`
		Start int       `json:"start"`
		End   int       `json:"end"`
	}
	start := strings.Index(strings.ToLower(text), strings.ToLower(word))
	var subs []submatch
	if start >= 0 {
		subs = append(subs, submatch{Match: textField{Text: text[start : start+len(word)]}, Start: start, End: start + len(word)})
	}
	records := []any{
		map[string]any{"type": "begin", "data": map[string]any{"path": textField{Text: path}}},
		map[string]any{"type": "match", "data": map[string]any{
			"path":            textField{Text: path},
			"lines":           textField{Text: text + "\n"},
			"line_number":     line,
			"absolute_offset": 0,
			"submatches":      subs,
		}},
		map[string]any{"type": "end", "data": map[string]any{"path": textField{Text: path}, "binary_offset": nil}},
	}
	for _, r := range records {
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		out.Write(data)
		out.WriteByte('\n')
	}
	return nil
}
