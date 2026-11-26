// Package pandoc is the document conversion profile of the CLI runner
// (E13-4, ADR 0053): pandoc converts between Markdown, Word, OpenDocument,
// HTML and PDF.
//
// The input files are read through fsguard, and --output and
// --extract-media are written through it: converting to a file is a write.
// pandoc always runs with --sandbox, so its readers and writers touch only
// the files on the command line. Filters, Lua scripts, a data folder,
// defaults files, templates and the PDF engine are not in the allowlist:
// nothing runs code or reads a file the command line does not name.
package pandoc

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/cli"
)

// ID is the profile's id: the prefix of its tools (pandoc.write).
const ID = "pandoc"

// Formats are the formats pandoc reads and writes here.
var (
	inputs  = []string{"markdown", "gfm", "commonmark", "docx", "odt", "html", "latex", "rst", "plain"}
	outputs = []string{"markdown", "gfm", "commonmark", "docx", "odt", "html", "pdf", "latex", "rst", "plain"}
)

// Profile is the pandoc profile.
func Profile() cli.Profile {
	return cli.Profile{
		ID: ID, Binary: "pandoc",
		Description: "pandoc: convert a document between Markdown, Word (docx), OpenDocument (odt), HTML and PDF. " +
			"Give the input file and --output with the file to write (its extension picks the format), or --to to print the result.",
		Env:       []string{"HOME", "USERPROFILE", "LANG", "LC_ALL", "PATH", "SystemRoot", "TMPDIR", "TEMP", "TMP"},
		FixedArgs: []string{"--sandbox"},
		Timeout:   2 * time.Minute,
		Commands: []cli.Command{{
			Effect: cli.Read, Args: 16, ArgKinds: []cli.Kind{cli.PathIn},
			Flags: []cli.Flag{
				{Names: []string{"--from", "-f", "-r", "--read"}, Value: true, Values: inputs},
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

// markdown are the readers that take raw LaTeX.
var markdown = map[string]bool{"markdown": true, "gfm": true, "commonmark": true}

// refine closes what a PDF opens: pandoc makes a PDF with LaTeX, which
// reads any file a raw \input names, and --sandbox does not cover it. For
// a PDF, a Markdown reader is told to drop raw LaTeX (its format names are
// a closed list, so the extension is appended safely), and a metadata or
// variable value may not hold a backslash.
func refine(call *cli.Call, _ json.RawMessage, _ *fsguard.Guard) error {
	if !pdfOutput(call) {
		return nil
	}
	for _, flag := range []string{"--metadata", "--variable"} {
		for _, v := range call.Flags[flag] {
			if strings.Contains(v, `\`) {
				return cli.Refuse("a PDF takes no LaTeX in a metadata or variable value", errcode.CLIFlagValue, "flag", flag)
			}
		}
	}
	from := "markdown"
	if f := call.Flags["--from"]; len(f) > 0 {
		from = f[0]
	} else {
		for _, in := range call.Args {
			if !isMarkdownFile(in) {
				return nil // pandoc picks the reader from the extension: none takes raw LaTeX
			}
		}
	}
	if !markdown[from] {
		return nil
	}
	safe := from + "-raw_tex-raw_attribute"
	if from == "commonmark" {
		safe = "commonmark_x-raw_attribute"
	}
	for i, a := range call.Argv {
		if fromFlag(a) {
			call.Argv = append(call.Argv[:i:i], call.Argv[i+1:]...)
			if !strings.Contains(a, "=") && i < len(call.Argv) {
				call.Argv = append(call.Argv[:i:i], call.Argv[i+1:]...) // its value
			}
			break
		}
	}
	call.Argv = append(call.Argv, "--from="+safe)
	return nil
}

func fromFlag(a string) bool {
	name, _, _ := strings.Cut(a, "=")
	switch name {
	case "--from", "-f", "-r", "--read":
		return true
	}
	return false
}

func pdfOutput(call *cli.Call) bool {
	for _, t := range call.Flags["--to"] {
		if t == "pdf" {
			return true
		}
	}
	for _, o := range call.Flags["--output"] {
		if strings.EqualFold(filepath.Ext(o), ".pdf") {
			return true
		}
	}
	return false
}

func isMarkdownFile(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".md", ".markdown", ".txt", "":
		return true
	}
	return false
}
