package attachment

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// DefaultMaxSheetRows is the default number of rows of one sheet the model
// reads (E17-11).
const DefaultMaxSheetRows = 1000

// The media types of spreadsheets: their sheets are cut to the row limit.
const (
	mediaODS = "application/vnd.oasis.opendocument.spreadsheet"
	// mediaOLE is a Compound File (OLE2) container of no format Kleia
	// recognises: an Outlook message, an old Works file...
	mediaOLE = "application/x-ole-storage"
)

// The media types of the legacy Office formats, refused with
// attachment.legacy_office, and of an encrypted OOXML document (an OLE
// container too), refused with attachment.encrypted.
const (
	mediaDoc          = "application/msword"
	mediaXls          = "application/vnd.ms-excel"
	mediaPpt          = "application/vnd.ms-powerpoint"
	mediaEncryptedOOX = "application/x-encrypted-ooxml"
)

// legacyFormats maps a legacy Office media type to the format it names.
var legacyFormats = map[string]string{mediaDoc: "doc", mediaXls: "xls", mediaPpt: "ppt"}

// oleMagic opens every Compound File (OLE2) container.
const oleMagic = "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"

// oleStreams name, in UTF-16LE as a Compound File directory stores them,
// the stream telling each format apart: the first found wins. An encrypted
// OOXML document is checked first: it has no stream of the others.
var oleStreams = []struct{ stream, mediaType string }{
	{"EncryptedPackage", mediaEncryptedOOX},
	{"WordDocument", mediaDoc},
	{"Workbook", mediaXls},
	{"Book", mediaXls},
	{"PowerPoint Document", mediaPpt},
}

// ole tells the format of a Compound File container from the names of its
// streams. The directory is not parsed: its entries hold the names in
// UTF-16LE, which a search finds wherever the directory sectors are.
func ole(data []byte) string {
	for _, s := range oleStreams {
		if bytes.Contains(data, utf16LE(s.stream)) {
			return s.mediaType
		}
	}
	return mediaOLE
}

func utf16LE(s string) []byte {
	out := make([]byte, 0, 2*len(s))
	for i := range len(s) {
		out = append(out, s[i], 0)
	}
	return out
}

// refuseOffice is the refusal of a legacy Office document
// (attachment.legacy_office, with its format: doc, xls, ppt) or of an
// encrypted OOXML one (attachment.encrypted); nil for any other media type.
// The format is the one the name's extension says, when it says one, the
// one the stream names tell otherwise.
func refuseOffice(name, mediaType string) error {
	if mediaType == mediaEncryptedOOX {
		return refuse(errcode.AttachmentEncrypted, "name", name)
	}
	format, legacy := legacyFormats[mediaType]
	if !legacy && mediaType != mediaOLE {
		return nil
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		switch ext := strings.ToLower(name[i+1:]); ext {
		case "doc", "xls", "ppt":
			format, legacy = ext, true
		}
	}
	if !legacy {
		return nil
	}
	return refuse(errcode.AttachmentLegacyOffice, "name", name, "format", format)
}

// IsSpreadsheet tells the media types of spreadsheets (XLSX, ODS).
func IsSpreadsheet(mediaType string) bool {
	base, _, _ := strings.Cut(mediaType, ";")
	base = strings.TrimSpace(base)
	return base == mediaXlsx || base == mediaODS
}

// CapSheets cuts each sheet of the Markdown of a spreadsheet to maxRows
// rows: every sheet is a "## <name>" heading then one table (the shape the
// extractor writes, ADR 0030). A longer table keeps its header row and its
// first maxRows rows, followed by a marker the model reads,
// `[sheet "Sales" truncated: 1000 of 5000 rows]`; the cut sheets are
// returned in order. A text of no such table is returned as is.
func CapSheets(text string, maxRows int) (string, []ports.SheetCut) {
	if maxRows <= 0 {
		maxRows = DefaultMaxSheetRows
	}
	lines := strings.SplitAfter(text, "\n")
	var (
		out   strings.Builder
		cuts  []ports.SheetCut
		sheet string
		// rows counts the data rows of the current table, -2 before its
		// header row, -1 before its delimiter row.
		rows    = -2
		inTable = false
	)
	end := func() {
		if inTable && rows > maxRows {
			cuts = append(cuts, ports.SheetCut{Sheet: sheet, Shown: maxRows, Total: rows})
			out.WriteString("\n" + SheetMarker(sheet, maxRows, rows) + "\n")
		}
		inTable, rows = false, -2
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "|") {
			end()
			if name, ok := strings.CutPrefix(line, "## "); ok {
				sheet = unescapeMarkdown(strings.TrimSpace(name))
			}
			out.WriteString(line)
			continue
		}
		inTable = true
		rows++
		if rows <= maxRows {
			out.WriteString(line)
		}
	}
	end()
	return out.String(), cuts
}

// SheetMarker is the line the model reads after a sheet cut to its first
// rows.
func SheetMarker(sheet string, shown, total int) string {
	return "[sheet " + strconv.Quote(sheet) + " truncated: " + strconv.Itoa(shown) + " of " + strconv.Itoa(total) + " rows]"
}

// unescapeMarkdown removes the backslashes the extractor puts before the
// punctuation of a heading: the name of a sheet as the user sees it.
func unescapeMarkdown(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isASCIIPunct(c byte) bool {
	return strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", c) >= 0
}
