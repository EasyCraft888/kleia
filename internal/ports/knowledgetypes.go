package ports

import (
	"maps"
	"slices"
)

// The formats the knowledge index reads, by extension (lowercase, without
// its dot): the files of the indexed folders (ADR 0066) and, by default,
// the attachments of the indexed mail (ADR 0068).

// knowledgeTextExtensions are plain-text formats, read as they are.
// Indexing reads a file and never runs it, so source code is here. Left
// out: HTML, whose markup would drown its text, and secret-holding files
// (.env, keys): the content of an indexed file may go to a provider.
var knowledgeTextExtensions = []string{
	// Documents and markup.
	"md", "markdown", "txt", "text", "rst", "adoc", "asciidoc", "org", "tex", "log",
	// Data and configuration.
	"csv", "tsv", "json", "jsonl", "ndjson", "yaml", "yml", "toml", "xml", "ini", "cfg", "conf",
	// Source code.
	"go", "rs", "c", "h", "cc", "cpp", "hpp", "cs", "java", "kt", "swift", "m", "scala",
	"js", "jsx", "mjs", "ts", "tsx", "py", "rb", "php", "pl", "lua", "r", "dart", "zig",
	"sh", "bash", "zsh", "fish", "ps1", "sql", "proto", "graphql", "css", "scss", "vue", "svelte",
	"diff", "patch",
}

// knowledgeDocumentTypes are the documents read through the document
// analysis router, with the media type the router finds their type from:
// the OpenDocument files of LibreOffice are Office documents like their
// Word, Excel and PowerPoint counterparts, an EPUB is a book (ADR 0067).
// Legacy Office formats stay out (ADR 0030).
var knowledgeDocumentTypes = map[string]string{
	"pdf":  "application/pdf",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet",
	"odp":  "application/vnd.oasis.opendocument.presentation",
	"epub": "application/epub+zip",
}

// KnowledgeTextType tells whether ext is a plain-text format the index
// reads as it is.
func KnowledgeTextType(ext string) bool { return slices.Contains(knowledgeTextExtensions, ext) }

// KnowledgeDocumentType is the media type of a document the index reads
// through the document analysis router; false for any other extension.
func KnowledgeDocumentType(ext string) (string, bool) {
	t, ok := knowledgeDocumentTypes[ext]
	return t, ok
}

// KnowledgeIndexedTypes are every format the index reads, sorted: the
// default types of the attachments of the indexed mail.
func KnowledgeIndexedTypes() []string {
	out := slices.Concat(knowledgeTextExtensions, slices.Collect(maps.Keys(knowledgeDocumentTypes)))
	slices.Sort(out)
	return out
}

// KnowledgeTypeOfMedia is the extension of a media type the index reads,
// for a file without one; false when the index does not read it.
func KnowledgeTypeOfMedia(mediaType string) (string, bool) {
	for ext, t := range knowledgeDocumentTypes {
		if t == mediaType {
			return ext, true
		}
	}
	ext, ok := textMediaTypes[mediaType]
	return ext, ok
}

// textMediaTypes are the media types of the plain-text formats a file
// without an extension may be declared with.
var textMediaTypes = map[string]string{
	"text/plain":       "txt",
	"text/markdown":    "md",
	"text/csv":         "csv",
	"application/json": "json",
}
