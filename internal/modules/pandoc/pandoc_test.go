package pandoc_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/pandoc"
	"github.com/easycraft/kleia/internal/ports"
)

func commandLine(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := cli.Deps{Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{dir}} }}
	for _, h := range cli.Handlers(pandoc.Profile(), d) {
		if h.Spec().Name == "pandoc.write" {
			raw, _ := json.Marshal(map[string]any{"args": argv})
			prep, err := h.(command.Preparer).Prepare(context.Background(), raw)
			return strings.ReplaceAll(prep.Details["command"], dir+string(filepath.Separator), ""), err
		}
	}
	t.Fatal("no pandoc.write")
	return "", nil
}

func TestPDFReadersDropRawLaTeX(t *testing.T) {
	cases := map[string][]string{
		"pandoc --sandbox a.md -o a.pdf --from=gfm-raw_tex-raw_attribute":           {"a.md", "--from", "gfm", "-o", "a.pdf"},
		"pandoc --sandbox a.md -o a.pdf --from=commonmark_x-raw_attribute":          {"a.md", "-f=commonmark", "-o", "a.pdf"},
		"pandoc --sandbox a.docx -o a.pdf":                                          {"a.docx", "-o", "a.pdf"},
		"pandoc --sandbox a.html --from html -o a.pdf":                              {"a.html", "--from", "html", "-o", "a.pdf"},
		"pandoc --sandbox a.md -o a.docx":                                           {"a.md", "-o", "a.docx"},
		"pandoc --sandbox a.md --to pdf -o x --from=markdown-raw_tex-raw_attribute": {"a.md", "--to", "pdf", "-o", "x"},
	}
	for want, argv := range cases {
		got, err := commandLine(t, argv...)
		if err != nil || got != want {
			t.Errorf("%v: %q %v, want %q", argv, got, err, want)
		}
	}
	if _, err := commandLine(t, "a.md", "-M", `title=\input{x}`, "-o", "a.pdf"); err == nil {
		t.Error("a backslash in a metadata value of a PDF is refused")
	}
	if _, err := commandLine(t, "a.md", "-M", `title=\emph{x}`, "-o", "a.docx"); err != nil {
		t.Errorf("a docx takes it: %v", err)
	}
}

func TestTheProfileIsWellFormed(t *testing.T) {
	if err := cli.Check(pandoc.Profile()); err != nil {
		t.Fatal(err)
	}
}
