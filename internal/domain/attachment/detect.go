package attachment

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/easycraft/kleia/internal/ports"
)

// Media types detected by Detect, beyond the ones written in place.
const (
	mediaText = "text/plain; charset=utf-8"
	mediaDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	mediaXlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	mediaPptx = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	// mediaUnknown is reported for a content Detect does not recognise.
	mediaUnknown = "application/octet-stream"
	mediaZip     = "application/zip"
	// maxZipEntry bounds what is read of the entry naming an office
	// document's type: a hostile archive cannot make the sniffing inflate
	// more than this.
	maxZipEntry = 1 << 20
	// maxZipEntries bounds the entries of an archive looked at for the one
	// naming an OOXML document's type.
	maxZipEntries = 64
)

// signature is a magic number at an offset of the content, inside a
// container (RIFF, FORM) when the format is one.
type signature struct {
	offset    int
	magic     string
	mediaType string
	container string
}

// signatures are checked in order; the first match wins.
var signatures = []signature{
	{0, "\x89PNG\r\n\x1a\n", "image/png", ""},
	{0, "\xff\xd8\xff", "image/jpeg", ""},
	{0, "GIF87a", "image/gif", ""},
	{0, "GIF89a", "image/gif", ""},
	{8, "WEBP", "image/webp", "RIFF"},
	{0, "%PDF-", "application/pdf", ""},
	{0, "ID3", "audio/mpeg", ""},
	{0, "fLaC", "audio/flac", ""},
	{0, "OggS", "audio/ogg", ""},
	{8, "WAVE", "audio/wav", "RIFF"},
	{8, "AVI ", "video/x-msvideo", "RIFF"},
	{8, "AIFF", "audio/aiff", "FORM"},
}

// odf are the OpenDocument media types Kleia takes.
var odf = []string{
	"application/vnd.oasis.opendocument.text",
	"application/vnd.oasis.opendocument.spreadsheet",
	"application/vnd.oasis.opendocument.presentation",
}

// ooxml maps the content type of an OOXML document's main part to its media
// type.
var ooxml = []struct{ marker, mediaType string }{
	{"wordprocessingml.document.main", mediaDocx},
	{"spreadsheetml.sheet.main", mediaXlsx},
	{"presentationml.presentation.main", mediaPptx},
	// Macro-enabled documents are recognised to be refused by name
	// (attachment.unsupported_type): Kleia never takes a file that could
	// run code when the user opens it again from the conversation (E17-11).
	{"ms-word.document.macroEnabled.main", "application/vnd.ms-word.document.macroEnabled.12"},
	{"ms-excel.sheet.macroEnabled.main", "application/vnd.ms-excel.sheet.macroEnabled.12"},
	{"ms-powerpoint.presentation.macroEnabled.main", "application/vnd.ms-powerpoint.presentation.macroEnabled.12"},
}

// Detect finds the media type of an attachment from its bytes, never from
// its name, and the kind that goes with it. ok is false for a content that is
// not an image, a text, a PDF, an office document, an audio or a video file;
// the media type is then what was recognised ("application/zip",
// "application/octet-stream").
func Detect(data []byte) (mediaType string, kind ports.AttachmentKind, ok bool) {
	mediaType = sniff(data)
	kind, ok = KindOf(mediaType)
	return mediaType, kind, ok
}

// KindOf returns the kind of an attachment of this media type; false if
// Kleia does not take it.
func KindOf(mediaType string) (ports.AttachmentKind, bool) {
	switch base, _, _ := strings.Cut(mediaType, ";"); {
	case base == "image/png", base == "image/jpeg", base == "image/gif", base == "image/webp":
		return ports.AttachmentImage, true
	case strings.HasPrefix(base, "text/"):
		return ports.AttachmentText, true
	case base == "application/pdf":
		return ports.AttachmentPDF, true
	case base == mediaDocx, base == mediaXlsx, base == mediaPptx, slices.Contains(odf, base):
		return ports.AttachmentOffice, true
	case strings.HasPrefix(base, "audio/"):
		return ports.AttachmentAudio, true
	case strings.HasPrefix(base, "video/"):
		return ports.AttachmentVideo, true
	default:
		return "", false
	}
}

func sniff(data []byte) string {
	for _, s := range signatures {
		if hasAt(data, s.offset, s.magic) && hasAt(data, 0, s.container) {
			return s.mediaType
		}
	}
	switch {
	case hasAt(data, 0, "PK\x03\x04"):
		return office(data)
	case hasAt(data, 0, oleMagic):
		return ole(data)
	case hasAt(data, 4, "ftyp"):
		return isoMedia(data)
	case hasAt(data, 0, "\x1a\x45\xdf\xa3"):
		if bytes.Contains(head(data, 64), []byte("webm")) {
			return "video/webm"
		}
		return "video/x-matroska"
	case hasAt(data, 0, "\xfe\xff"):
		return mediaUTF16BE
	case hasAt(data, 0, "\xff\xfe"):
		// Before the MPEG frame sync, which this byte order mark matches.
		return mediaUTF16LE
	case len(data) >= 2 && data[0] == 0xff && data[1]&0xe0 == 0xe0:
		// An MPEG audio frame without an ID3 tag: layer 0 is AAC (ADTS).
		if data[1]&0x06 == 0 {
			return "audio/aac"
		}
		return "audio/mpeg"
	}
	return text(data)
}

// office tells an office document (OOXML, ODF) from any other zip archive,
// from the entry that names its type. Only the first entries are looked at,
// and only the first entry of a name is inflated: a hostile archive cannot
// make the sniffing inflate more than one bounded entry.
func office(data []byte) string {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(r.File) == 0 {
		return mediaZip
	}
	// ODF: the first entry is "mimetype", stored uncompressed, and holds the
	// media type. Its content is only compared, never returned.
	if first := r.File[0]; first.Name == "mimetype" {
		if first.Method != zip.Store {
			return mediaZip
		}
		t := strings.TrimSpace(entry(first))
		for _, known := range odf {
			if t == known {
				return odfMacros(r.File, known)
			}
		}
		return mediaZip
	}
	for i, f := range r.File {
		if i == maxZipEntries {
			break
		}
		if f.Name != "[Content_Types].xml" {
			continue
		}
		t := entry(f)
		for _, o := range ooxml {
			if strings.Contains(t, o.marker) {
				return o.mediaType
			}
		}
		break // the first entry of that name only
	}
	return mediaZip
}

// odfMacros returns the media type of an ODF package, refused
// (macroEnabled) when the names of its first entries hold macros: Basic or
// script libraries. Only names are read, never content (E17-11).
func odfMacros(files []*zip.File, mediaType string) string {
	for i, f := range files {
		if i == maxZipEntries {
			break
		}
		if strings.HasPrefix(f.Name, "Basic/") || strings.HasPrefix(f.Name, "Scripts/") {
			return mediaType + odfMacroSuffix
		}
	}
	return mediaType
}

// odfMacroSuffix marks the media type of an ODF package holding macros,
// which KindOf does not take.
const odfMacroSuffix = ".macroEnabled"

func entry(f *zip.File) string {
	rc, err := f.Open()
	if err != nil {
		return ""
	}
	defer func() { _ = rc.Close() }()
	b, _ := io.ReadAll(io.LimitReader(rc, maxZipEntry))
	return string(b)
}

// isoMedia reads the major brand of an ISO base media file. Only the brands
// of MP4, M4A, QuickTime and 3GP are audio or video; HEIC and AVIF photos
// share the container and are images; any other brand is unknown.
func isoMedia(data []byte) string {
	brand := string(head(data[8:], 4))
	switch brand {
	case "M4A ", "M4B ":
		return "audio/mp4"
	case "qt  ":
		return "video/quicktime"
	case "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "mp41", "mp42", "avc1", "M4V ", "dash":
		return "video/mp4"
	case "heic", "heix", "mif1", "msf1":
		return "image/heic"
	case "avif", "avis":
		return "image/avif"
	}
	if strings.HasPrefix(brand, "3gp") {
		return "video/3gpp"
	}
	return mediaUnknown
}

// text recognises a text file that is neither UTF-16 nor of a known
// format (isText): UTF-8, with or without a byte order mark, or
// Windows-1252 when it is not valid UTF-8. Code, Markdown, CSV, JSON, YAML,
// XML and HTML are all text/plain: HTML is source, never rendered.
func text(data []byte) string { return isText(data) }

func hasAt(data []byte, offset int, magic string) bool {
	return len(data) >= offset+len(magic) && string(data[offset:offset+len(magic)]) == magic
}

func head(data []byte, n int) []byte {
	if len(data) < n {
		return data
	}
	return data[:n]
}
