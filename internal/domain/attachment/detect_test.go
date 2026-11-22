package attachment_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// zipped builds an archive; a "mimetype" entry is stored uncompressed, as
// ODF requires.
func zipped(t *testing.T, entries ...string) []byte {
	t.Helper()
	return zippedWith(t, zip.Store, entries...)
}

func zippedWith(t *testing.T, mimetypeMethod uint16, entries ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i+1 < len(entries); i += 2 {
		method := zip.Deflate
		if entries[i] == "mimetype" {
			method = mimetypeMethod
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: entries[i], Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entries[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name      string
		data      []byte
		mediaType string
		kind      ports.AttachmentKind
	}{
		{"png", []byte("\x89PNG\r\n\x1a\nrest"), "image/png", ports.AttachmentImage},
		{"jpeg", []byte("\xff\xd8\xff\xdb"), "image/jpeg", ports.AttachmentImage},
		{"gif87", []byte("GIF87a..."), "image/gif", ports.AttachmentImage},
		{"gif89", []byte("GIF89a..."), "image/gif", ports.AttachmentImage},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp", ports.AttachmentImage},
		{"pdf", []byte("%PDF-1.4"), "application/pdf", ports.AttachmentPDF},
		{"mp3 id3", []byte("ID3\x03"), "audio/mpeg", ports.AttachmentAudio},
		{"mp3 frame", []byte{0xff, 0xfb, 0x90, 0x00}, "audio/mpeg", ports.AttachmentAudio},
		{"aac adts", []byte{0xff, 0xf1, 0x50, 0x80}, "audio/aac", ports.AttachmentAudio},
		{"flac", []byte("fLaC\x00"), "audio/flac", ports.AttachmentAudio},
		{"ogg", []byte("OggS\x00"), "audio/ogg", ports.AttachmentAudio},
		{"wav", []byte("RIFF\x00\x00\x00\x00WAVEfmt "), "audio/wav", ports.AttachmentAudio},
		{"aiff", []byte("FORM\x00\x00\x00\x00AIFF"), "audio/aiff", ports.AttachmentAudio},
		{"m4a", []byte("\x00\x00\x00\x20ftypM4A \x00"), "audio/mp4", ports.AttachmentAudio},
		{"mp4", []byte("\x00\x00\x00\x20ftypisom\x00"), "video/mp4", ports.AttachmentVideo},
		{"mp4 mp42", []byte("\x00\x00\x00\x20ftypmp42\x00"), "video/mp4", ports.AttachmentVideo},
		{"3gp", []byte("\x00\x00\x00\x20ftyp3gp5\x00"), "video/3gpp", ports.AttachmentVideo},
		{"quicktime", []byte("\x00\x00\x00\x14ftypqt  \x00"), "video/quicktime", ports.AttachmentVideo},
		{"avi", []byte("RIFF\x00\x00\x00\x00AVI LIST"), "video/x-msvideo", ports.AttachmentVideo},
		{"webm", []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm"), "video/webm", ports.AttachmentVideo},
		{"matroska", []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x88matroska"), "video/x-matroska", ports.AttachmentVideo},
		{"text", []byte("hello\tworld\r\n"), "text/plain; charset=utf-8", ports.AttachmentText},
		{"text with bom", []byte("\xef\xbb\xbfcafé"), "text/plain; charset=utf-8", ports.AttachmentText},
		{"empty", nil, "text/plain; charset=utf-8", ports.AttachmentText},
		{"utf-16be", []byte("\xfe\xff\x00h"), "text/plain; charset=utf-16be", ports.AttachmentText},
		{"utf-16le", []byte("\xff\xfeh\x00"), "text/plain; charset=utf-16le", ports.AttachmentText},
		{"windows-1252", []byte("caf\xe9 \x80"), "text/plain; charset=windows-1252", ports.AttachmentText},
		{"log with a few escapes", []byte("\x1b[31merror\x1b[0m: disk is full, retrying in five seconds\n"), "text/plain; charset=utf-8", ports.AttachmentText},
		{"html is source", []byte("<!doctype html><script>alert(1)</script>"), "text/plain; charset=utf-8", ports.AttachmentText},
		{"docx", zipped(t, "[Content_Types].xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"),
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document", ports.AttachmentOffice},
		{"ods", zipped(t, "mimetype", "application/vnd.oasis.opendocument.spreadsheet"),
			"application/vnd.oasis.opendocument.spreadsheet", ports.AttachmentOffice},
	}
	for _, c := range cases {
		mediaType, kind, ok := attachment.Detect(c.data)
		if !ok || mediaType != c.mediaType || kind != c.kind {
			t.Errorf("%s: %q %q %v, want %q %q", c.name, mediaType, kind, ok, c.mediaType, c.kind)
		}
	}
}

func TestDetectRefuses(t *testing.T) {
	cases := []struct {
		name      string
		data      []byte
		mediaType string
	}{
		{"binary", []byte{0x00, 0x01, 0x02}, "application/octet-stream"},
		{"delete char", []byte("a\x7fb"), "application/octet-stream"},
		{"control characters", []byte("ab\x01\x02\x03cd"), "application/octet-stream"},
		{"windows-1252 with nul", []byte("caf\xe9\x00"), "application/octet-stream"},
		{"zip", zipped(t, "a.txt", "hello"), "application/zip"},
		{"zip with a foreign mimetype", zipped(t, "mimetype", "application/epub+zip"), "application/zip"},
		{"zip with other content types", zipped(t, "[Content_Types].xml", "<Types/>"), "application/zip"},
		{"broken zip", []byte("PK\x03\x04broken"), "application/zip"},
		{"riff of another kind", []byte("RIFF\x00\x00\x00\x00CDXA"), "application/octet-stream"},
		{"bmp", []byte("BM\x00\x00\x00\x00"), "application/octet-stream"},
		{"heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"), "image/heic"},
		{"heif", []byte("\x00\x00\x00\x18ftypmif1\x00\x00\x00\x00mif1heic"), "image/heic"},
		{"avif", []byte("\x00\x00\x00\x1cftypavif\x00\x00\x00\x00avifmif1"), "image/avif"},
		{"unknown iso brand", []byte("\x00\x00\x00\x18ftypcrx \x00"), "application/octet-stream"},
		{"odf with an unknown type", zipped(t, "mimetype", "application/vnd.oasis.opendocument.text\x00evil"), "application/zip"},
		{"odf graphics", zipped(t, "mimetype", "application/vnd.oasis.opendocument.graphics"), "application/zip"},
		{"odf mimetype compressed", zippedWith(t, zip.Deflate, "mimetype", "application/vnd.oasis.opendocument.text"), "application/zip"},
		{"odf mimetype not first", zipped(t, "a.txt", "x", "mimetype", "application/vnd.oasis.opendocument.text"), "application/zip"},
		{"content types after the bound", zipped(t, append(manyEntries(70), "[Content_Types].xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml")...), "application/zip"},
		{"second content types", zipped(t, "[Content_Types].xml", "<Types/>", "[Content_Types].xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"), "application/zip"},
	}
	for _, c := range cases {
		mediaType, kind, ok := attachment.Detect(c.data)
		if ok || mediaType != c.mediaType || kind != "" {
			t.Errorf("%s: %q %q %v, want %q refused", c.name, mediaType, kind, ok, c.mediaType)
		}
	}
}

func TestKindOf(t *testing.T) {
	for mediaType, want := range map[string]ports.AttachmentKind{
		"text/markdown":   ports.AttachmentText,
		"image/png":       ports.AttachmentImage,
		"application/pdf": ports.AttachmentPDF,
		"application/vnd.oasis.opendocument.presentation": ports.AttachmentOffice,
		"audio/ogg; codecs=opus":                          ports.AttachmentAudio,
		"video/webm":                                      ports.AttachmentVideo,
	} {
		if got, ok := attachment.KindOf(mediaType); !ok || got != want {
			t.Errorf("%s: %q %v", mediaType, got, ok)
		}
	}
	for _, mediaType := range []string{"image/bmp", "application/zip", "application/json"} {
		if _, ok := attachment.KindOf(mediaType); ok {
			t.Errorf("%s accepted", mediaType)
		}
	}
}

func manyEntries(n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("f%d.txt", i), "x")
	}
	return out
}
