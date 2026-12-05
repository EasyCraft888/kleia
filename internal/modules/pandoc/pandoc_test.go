package pandoc_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/pandoc"
	"github.com/easycraft/kleia/internal/ports"
)

const safeReader = "--from=markdown-raw_tex-raw_attribute-tex_math_dollars-tex_math_single_backslash-tex_math_double_backslash-latex_macros"

// recorder is a runner that runs nothing and keeps the request.
type recorder struct{ request ports.ProcessRequest }

func (runner *recorder) Run(_ context.Context, request ports.ProcessRequest) (ports.ProcessResult, error) {
	runner.request = request
	return ports.ProcessResult{}, nil
}

type locator struct{}

func (locator) Locate(name string) (string, error) { return "/usr/bin/" + name, nil }

// writeTool is pandoc.write over a temporary allowed folder; it returns the
// folder too, with its trailing separator.
func writeTool(t *testing.T, runner ports.ProcessRunner, environ []string) (command.Handler, string) {
	t.Helper()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	deps := cli.Deps{
		Runner: runner, Locator: locator{},
		Settings: func() ports.Settings { return ports.Settings{AllowedFolders: []string{folder}} },
		Environ:  func() []string { return environ },
	}
	for _, handler := range cli.Handlers(pandoc.Profile(), deps) {
		if handler.Spec().Name == "pandoc.write" {
			return handler, folder + string(filepath.Separator)
		}
	}
	t.Fatal("no pandoc.write")
	return nil, ""
}

func arguments(argv ...string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"args": argv})
	return raw
}

// commandLine is the command line the approval window shows, with the
// allowed folder taken out.
func commandLine(t *testing.T, argv ...string) (string, error) {
	t.Helper()
	handler, folder := writeTool(t, &recorder{}, nil)
	prepared, err := handler.(command.Preparer).Prepare(context.Background(), arguments(argv...))
	return strings.ReplaceAll(prepared.Details["command"], folder, ""), err
}

// For a PDF, every Markdown-family reader, named or not, becomes the safe
// Markdown reader; a Word or OpenDocument input keeps its own; a
// conversion to another format is left as it is.
func TestAPDFReadsMarkdownWithoutTeX(t *testing.T) {
	cases := map[string][]string{
		"pandoc --sandbox a.md -o a.pdf " + safeReader:         {"a.md", "--from", "gfm", "-o", "a.pdf"},
		"pandoc --sandbox a.md -o A.PDF " + safeReader:         {"a.md", "-f=commonmark", "-o", "A.PDF"},
		"pandoc --sandbox a.md --to pdf -o a.x " + safeReader:  {"a.md", "--read", "markdown", "--to", "pdf", "-o", "a.x"},
		"pandoc --sandbox a.md --to pdf -o x " + safeReader:    {"a.md", "--to", "pdf", "-o", "x"},
		"pandoc --sandbox a.txt b.json -o a.pdf " + safeReader: {"a.txt", "b.json", "-o", "a.pdf"},
		"pandoc --sandbox a.docx -o a.pdf":                     {"a.docx", "-o", "a.pdf"},
		"pandoc --sandbox a.md -o a.docx":                      {"a.md", "-o", "a.docx"},
		"pandoc --sandbox a.tex --from latex -o a.docx":        {"a.tex", "--from", "latex", "-o", "a.docx"},
	}
	for want, argv := range cases {
		got, err := commandLine(t, argv...)
		if err != nil || got != want {
			t.Errorf("%v: %q %v, want %q", argv, got, err, want)
		}
	}
}

// A PDF is never made from LaTeX, reStructuredText or HTML, named or picked
// from an input's extension.
func TestAPDFFromTeXIsRefused(t *testing.T) {
	for _, argv := range [][]string{
		{"a.tex", "--from", "latex", "-o", "a.pdf"},
		{"a.txt", "-r", "rst", "--to", "pdf", "-o", "a.x"},
		{"a.tex", "-o", "a.pdf"},
		{"a.LaTeX", "-o", "a.pdf"},
		{"a.md", "b.rst", "-o", "a.pdf"},
		{"a.html", "--from", "html", "-o", "a.pdf"},
		{"a.md", "b.HTM", "-o", "a.pdf"},
	} {
		_, err := commandLine(t, argv...)
		if code, ok := errcode.As(err); !ok || code.Code != errcode.PandocPDFFromTeX || !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%v: %v, want %s", argv, err, errcode.PandocPDFFromTeX)
		}
	}
}

// A backslash in a metadata or variable value is TeX for a PDF only.
func TestABackslashInAValueIsRefusedForAPDF(t *testing.T) {
	for _, argv := range [][]string{
		{"a.md", "-M", `title=\input{x}`, "-o", "a.pdf"},
		{"a.docx", "--variable=header-includes=\\input{x}", "-o", "a.pdf"},
	} {
		_, err := commandLine(t, argv...)
		if code, ok := errcode.As(err); !ok || code.Code != errcode.CLIFlagValue {
			t.Errorf("%v: %v, want %s", argv, err, errcode.CLIFlagValue)
		}
	}
	if _, err := commandLine(t, "a.md", "-M", `title=\emph{x}`, "-o", "a.docx"); err != nil {
		t.Errorf("a docx takes it: %v", err)
	}
}

// TeX runs paranoid whatever Kleia's environment says, and pandoc always
// runs sandboxed.
func TestPandocRunsSandboxedAndTeXParanoid(t *testing.T) {
	runner := &recorder{}
	handler, _ := writeTool(t, runner, []string{"HOME=/home/user", "openin_any=a", "openout_any=a", "SECRET=x"})
	if _, err := handler.Run(context.Background(), arguments("a.md", "-o", "a.pdf")); err != nil {
		t.Fatal(err)
	}
	if want := []string{"HOME=/home/user", "openin_any=p", "openout_any=p"}; !slices.Equal(runner.request.Env, want) {
		t.Errorf("env %q, want %q", runner.request.Env, want)
	}
	if len(runner.request.Args) == 0 || runner.request.Args[0] != "--sandbox" {
		t.Errorf("args %q", runner.request.Args)
	}
}

// TeX's caret notation writes a backslash without one (^^5c): a caret in a
// metadata or variable value is refused for a PDF too.
func TestACaretInAValueIsRefusedForAPDF(t *testing.T) {
	for _, argv := range [][]string{
		{"a.md", "-V", "header-includes=^^5cinput{secret}", "-o", "a.pdf"},
		{"a.docx", "--metadata=title=^^5cinput{x}", "--to", "pdf", "-o", "a.x"},
	} {
		_, err := commandLine(t, argv...)
		if code, ok := errcode.As(err); !ok || code.Code != errcode.CLIFlagValue {
			t.Errorf("%v: %v, want %s", argv, err, errcode.CLIFlagValue)
		}
	}
	if _, err := commandLine(t, "a.md", "-V", "title=2^10", "-o", "a.docx"); err != nil {
		t.Errorf("a docx takes it: %v", err)
	}
}

// Media are extracted only from Word, OpenDocument or EPUB inputs, read by
// their own reader.
func TestMediaAreExtractedOnlyFromDocuments(t *testing.T) {
	for _, argv := range [][]string{
		{"a.docx", "--extract-media", "media", "-o", "a.md"},
		{"a.ODT", "b.epub", "--extract-media=media", "--to", "markdown"},
		{"a.docx", "--from", "docx", "--extract-media", "media", "-o", "a.md"},
	} {
		if _, err := commandLine(t, argv...); err != nil {
			t.Errorf("%v: %v", argv, err)
		}
	}
	for _, argv := range [][]string{
		{"a.md", "--extract-media", "media", "-o", "a.docx"},
		{"a.html", "--extract-media", "media", "-o", "a.md"},
		{"a.docx", "b.md", "--extract-media", "media", "-o", "a.html"},
		{"a.docx", "--from", "markdown", "--extract-media", "media", "-o", "a.html"},
		{"--extract-media", "media", "--to", "markdown"},
	} {
		_, err := commandLine(t, argv...)
		if code, ok := errcode.As(err); !ok || code.Code != errcode.CLIFlagValue {
			t.Errorf("%v: %v, want %s", argv, err, errcode.CLIFlagValue)
		}
	}
}
