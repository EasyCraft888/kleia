// Package pandoc is the document conversion profile of the CLI runner
// (E13-4, restored by F16-4; ADR 0053 restated by ADR 0099): pandoc
// converts between Markdown, Word, OpenDocument, HTML and PDF.
//
// The input files are read through fsguard, and --output and
// --extract-media are written through it: converting to a file is a write.
// --extract-media takes only Word, OpenDocument or EPUB inputs: from a text
// input, a crafted data: URI makes pandoc before 3.1.6 write outside the
// folder named.
// pandoc always runs with --sandbox, so its readers and writers touch only
// the files on the command line. Filters, Lua scripts, a data folder,
// defaults files, a header to include, templates and the PDF engine are
// not in the allowlist: nothing runs code or reads a file the command line
// does not name.
//
// A PDF is made by TeX, which reads any file a raw \input names, and
// --sandbox does not cover the PDF engine (audit K-9). So a PDF never takes
// raw TeX from the input, nor a backslash or a caret (^^5c is a backslash)
// in a variable (refine), and TeX runs paranoid: openin_any=p and
// openout_any=p keep its reads and writes in the working folder.
package pandoc

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// ID is the profile's id: the prefix of its tools (pandoc.write).
const ID = "pandoc"

// Formats are the formats pandoc reads and writes here.
var (
	inputs  = []string{"markdown", "gfm", "commonmark", "docx", "odt", "html", "latex", "rst", "plain"}
	outputs = []string{"markdown", "gfm", "commonmark", "docx", "odt", "html", "pdf", "latex", "rst", "plain"}
)

// readerFlags are the spellings of the reader flag; the first is canonical.
var readerFlags = []string{"--from", "-f", "-r", "--read"}

// Profile is the pandoc profile.
func Profile() cli.Profile {
	return cli.Profile{
		ID: ID, Binary: "pandoc",
		Description: "pandoc: convert a document between Markdown, Word (docx), OpenDocument (odt), HTML and PDF. " +
			"Give the input file and --output with the file to write (its extension picks the format), or --to to print the result. " +
			"A PDF is made from Markdown, Word or OpenDocument, never from LaTeX, reStructuredText or HTML.",
		Env: []string{"HOME", "USERPROFILE", "LANG", "LC_ALL", "PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP"},
		// TeX in paranoid mode: it reads and writes only under the working
		// folder, whatever Kleia's environment or texmf.cnf says (K-9).
		FixedEnv:  []string{"openin_any=p", "openout_any=p"},
		FixedArgs: []string{"--sandbox"},
		Timeout:   2 * time.Minute,
		Commands: []cli.Command{{
			Effect: cli.Read, Args: 16, ArgKind: cli.PathIn,
			Flags: []cli.Flag{
				{Names: readerFlags, Value: true, Values: inputs},
				{Names: []string{"--to", "-t", "-w", "--write"}, Value: true, Values: outputs},
				{Names: []string{"--output", "-o"}, Value: true, Kind: cli.PathOut, Effect: cli.Write},
				{Names: []string{"--extract-media"}, Value: true, Kind: cli.PathOut, Effect: cli.Write},
				{Names: []string{"--reference-doc"}, Value: true, Kind: cli.PathIn},
				{Names: []string{"--standalone", "-s"}},
				{Names: []string{"--toc", "--table-of-contents"}},
				{Names: []string{"--toc-depth"}, Value: true},
				{Names: []string{"--number-sections", "-N"}},
				{Names: []string{"--shift-heading-level-by"}, Value: true},
				{Names: []string{"--wrap"}, Value: true, Values: []string{"auto", "none", "preserve"}},
				{Names: []string{"--columns"}, Value: true},
				{Names: []string{"--metadata", "-M"}, Value: true, Repeat: true},
				{Names: []string{"--variable", "-V"}, Value: true, Repeat: true},
			},
		}},
		Refine: refine,
	}
}

// safeMarkdown is the only reader a Markdown input to PDF gets: no raw TeX,
// no raw attribute, no TeX math (the LaTeX writer emits it verbatim) and no
// LaTeX macros.
const safeMarkdown = "markdown-raw_tex-raw_attribute-tex_math_dollars-tex_math_single_backslash-tex_math_double_backslash-latex_macros"

// Readers, by what a PDF does with them.
var (
	// texReaders hand their input to TeX as it is, or carry TeX math the
	// LaTeX writer emits verbatim (HTML math spans): refused for a PDF.
	texReaders = []string{"latex", "rst", "html"}
	// markdownReaders take raw TeX: replaced by safeMarkdown for a PDF.
	markdownReaders = []string{"markdown", "gfm", "commonmark"}
	// texExtensions are the inputs pandoc reads as LaTeX,
	// reStructuredText or HTML when no reader is named.
	texExtensions = []string{".tex", ".ltx", ".latex", ".rst", ".html", ".htm"}
	// documentExtensions are the inputs pandoc reads with a reader that
	// takes no raw TeX when none is named. Any other is read as Markdown
	// (or by a reader that may take raw TeX), so it gets safeMarkdown.
	documentExtensions = []string{".docx", ".odt"}
)

// refine closes what a PDF opens (audit K-9), and what media extraction
// opens. --extract-media runs only on Word, OpenDocument or EPUB inputs.
// For a PDF output: a backslash or a caret in a metadata or variable value
// is refused; a LaTeX, reStructuredText or
// HTML reader, named or picked from an input's extension, is refused; any
// other input but Word or OpenDocument is read with safeMarkdown, in place
// of the reader the model named.
func refine(call *cli.Call, _ json.RawMessage) error {
	if err := checkExtractMedia(call); err != nil {
		return err
	}
	if !pdfOutput(call) {
		return nil
	}
	for _, flag := range []string{"--metadata", "--variable"} {
		for _, value := range call.Flags[flag] {
			// A backslash is TeX, and so is TeX's caret notation: ^^5c is
			// a backslash (^^5cinput{secret}).
			if strings.ContainsAny(value, `\^`) {
				return fmt.Errorf("pandoc: %w", cli.Refuse("a PDF takes no TeX in a metadata or variable value", errcode.CLIFlagValue, "flag", flag))
			}
		}
	}
	if readers := call.Flags[readerFlags[0]]; len(readers) > 0 {
		format := baseFormat(readers[0])
		switch {
		case slices.Contains(texReaders, format):
			return refuseTeX(format)
		case slices.Contains(markdownReaders, format):
			forceSafeMarkdown(call)
		}
		return nil
	}
	markdownLike := false
	for _, input := range call.Args {
		extension := strings.ToLower(filepath.Ext(input))
		if slices.Contains(texExtensions, extension) {
			return refuseTeX(extension)
		}
		if !slices.Contains(documentExtensions, extension) {
			markdownLike = true
		}
	}
	if markdownLike {
		forceSafeMarkdown(call)
	}
	return nil
}

// mediaExtensions are the inputs --extract-media takes: documents that
// carry their media as files. From a text input (Markdown, HTML), pandoc
// before 3.1.6 writes a crafted data: URI's media outside the folder named.
var (
	mediaExtensions = []string{".docx", ".odt", ".epub"}
	mediaReaders    = []string{"docx", "odt", "epub"}
)

// checkExtractMedia refuses --extract-media unless every input is a Word,
// OpenDocument or EPUB file, and the reader named, if any, is one of
// theirs.
func checkExtractMedia(call *cli.Call) error {
	if !call.Has("--extract-media") {
		return nil
	}
	refused := len(call.Args) == 0
	for _, input := range call.Args {
		refused = refused || !slices.Contains(mediaExtensions, strings.ToLower(filepath.Ext(input)))
	}
	for _, reader := range call.Flags[readerFlags[0]] {
		refused = refused || !slices.Contains(mediaReaders, baseFormat(reader))
	}
	if refused {
		return fmt.Errorf("pandoc: %w", cli.Refuse("media are extracted only from Word, OpenDocument or EPUB inputs",
			errcode.CLIFlagValue, "flag", "--extract-media"))
	}
	return nil
}

func refuseTeX(source string) error {
	return fmt.Errorf("pandoc: %w", cli.Refuse("a PDF is never made from LaTeX, reStructuredText or HTML ("+source+"): TeX would read the files it names",
		errcode.PandocPDFFromTeX, "reader", source))
}

// baseFormat is a reader without its extensions: "latex+smart" → "latex".
func baseFormat(reader string) string {
	format, _, _ := strings.Cut(strings.SplitN(reader, "+", 2)[0], "-")
	return format
}

// forceSafeMarkdown removes the reader the model named, if any, and appends
// safeMarkdown.
func forceSafeMarkdown(call *cli.Call) {
	for index, argument := range call.Argv {
		name, _, inline := strings.Cut(argument, "=")
		if !slices.Contains(readerFlags, name) {
			continue
		}
		end := index + 1
		if !inline && end < len(call.Argv) {
			end++ // its value
		}
		call.Argv = slices.Delete(call.Argv, index, end)
		break
	}
	call.Argv = append(call.Argv, "--from="+safeMarkdown)
	call.Flags[readerFlags[0]] = []string{safeMarkdown}
}

func pdfOutput(call *cli.Call) bool {
	if slices.Contains(call.Flags["--to"], "pdf") {
		return true
	}
	for _, output := range call.Flags["--output"] {
		if strings.EqualFold(filepath.Ext(output), ".pdf") {
			return true
		}
	}
	return false
}
