package wails

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxFileName is the longest file name SafeFileName returns, in bytes:
// within every common file system's limit (255).
const maxFileName = 120

// fallbackName names an attachment whose name has nothing left.
const fallbackName = "attachment"

// textExtensions are the extensions a text attachment keeps: documents,
// data and source code that open in an editor. Anything a double-click runs
// (.command, .sh, .js, .vbs, .bat, .cmd, .ps1, .hta, .url, .desktop,
// .terminal, .applescript, .py, .rb, .pl…) or a browser renders (.html,
// .svg) is not here: such a text file is copied as <name>.txt.
var textExtensions = []string{
	".txt", ".md", ".markdown", ".csv", ".tsv", ".log", ".json", ".yaml", ".yml", ".xml", ".toml", ".ini", ".rst", ".tex",
	".diff", ".patch", ".go", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp", ".java", ".kt", ".swift", ".ts", ".tsx", ".css",
	".scss", ".sql", ".proto", ".cs", ".m", ".r", ".lua", ".dart", ".scala", ".zig",
}

// typeExtensions are, per detected media type (without parameters), the
// extensions an attachment keeps; the first is the one appended otherwise.
var typeExtensions = map[string][]string{
	"text/plain":      textExtensions,
	"image/png":       {".png"},
	"image/jpeg":      {".jpg", ".jpeg"},
	"image/gif":       {".gif"},
	"image/webp":      {".webp"},
	"application/pdf": {".pdf"},
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   {".docx"},
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         {".xlsx"},
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": {".pptx"},
	"application/vnd.oasis.opendocument.text":                                   {".odt"},
	"application/vnd.oasis.opendocument.spreadsheet":                            {".ods"},
	"application/vnd.oasis.opendocument.presentation":                           {".odp"},
	"audio/mpeg":       {".mp3"},
	"audio/flac":       {".flac"},
	"audio/ogg":        {".ogg", ".oga", ".opus"},
	"audio/wav":        {".wav"},
	"audio/aiff":       {".aiff", ".aif"},
	"audio/aac":        {".aac"},
	"audio/mp4":        {".m4a"},
	"video/mp4":        {".mp4", ".m4v"},
	"video/quicktime":  {".mov"},
	"video/webm":       {".webm"},
	"video/x-matroska": {".mkv"},
	"video/x-msvideo":  {".avi"},
	"video/3gpp":       {".3gp"},
}

// unknownExtension is appended for a media type with no extension known.
const unknownExtension = ".bin"

// windowsReserved are the device names Windows refuses as a file name, or
// as the part of it before the first dot.
var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true,
}

// portDigits are the numbers of the COM and LPT device names.
var portDigits = map[string]bool{
	"1": true, "2": true, "3": true, "4": true, "5": true, "6": true, "7": true, "8": true, "9": true,
	"¹": true, "²": true, "³": true,
}

func reservedOnWindows(name string) bool {
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimRight(stem, " "))
	if windowsReserved[stem] {
		return true
	}
	for _, device := range []string{"COM", "LPT"} {
		if digits, ok := strings.CutPrefix(stem, device); ok && portDigits[digits] {
			return true
		}
	}
	return false
}

// allowedExtension tells whether extension (lower case) is one an attachment of
// mediaType keeps, and gives the one to append otherwise.
func allowedExtension(mediaType, extension string) (bool, string) {
	base, _, _ := strings.Cut(mediaType, ";")
	extensions := typeExtensions[strings.ToLower(strings.TrimSpace(base))]
	if len(extensions) == 0 {
		return false, unknownExtension
	}
	for _, candidate := range extensions {
		if candidate == extension {
			return true, ""
		}
	}
	return false, extensions[0]
}

// SafeFileName turns the original name of an attachment of mediaType (the
// detected one) into the name of a copy on disk: its last element only (no
// path separator of any system), no control, format (bidi override,
// zero-width, BOM) or reserved character (a colon between two digits, the
// time of a pasted image, "14:05", becomes a dot, "14.05", as in the
// names of macOS screenshots), no leading dot (never a hidden
// file), no trailing dot or space, not a Windows device name, at most
// maxFileName bytes. Its extension is kept only when it is one of its media
// type's (typeExtensions); otherwise the type's is appended: a text file
// named run.command becomes run.command.txt, never a script the system
// runs when it is opened.
func SafeFileName(name, mediaType string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = timeColons(name)
	name = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) || strings.ContainsRune(`<>:"|?*`, character) || character == utf8.RuneError {
			return -1
		}
		return character
	}, name)
	name = strings.TrimRight(strings.TrimLeft(name, ". "), ". ")
	if name == "" {
		name = fallbackName
	}
	if reservedOnWindows(name) {
		name = "_" + name
	}
	extension := strings.ToLower(filepath.Ext(name))
	stem := name
	if ok, add := allowedExtension(mediaType, extension); ok {
		stem = strings.TrimSuffix(name, filepath.Ext(name))
		extension = filepath.Ext(name)
	} else {
		extension = add
	}
	stem = strings.TrimRight(truncateUTF8(stem, maxFileName-len(extension)), ". ")
	if stem == "" {
		stem = fallbackName
	}
	return stem + extension
}

// timeColons turns each colon between two digits into a dot.
func timeColons(name string) string {
	raw := []byte(name)
	for i := 1; i+1 < len(raw); i++ {
		if raw[i] == ':' && isDigit(raw[i-1]) && isDigit(raw[i+1]) {
			raw[i] = '.'
		}
	}
	return string(raw)
}

func isDigit(character byte) bool { return character >= '0' && character <= '9' }

// truncateUTF8 cuts text to at most limit bytes, on a character boundary.
func truncateUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
