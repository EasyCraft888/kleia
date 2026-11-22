package yamlconfig

import (
	"time"

	"github.com/easycraft/kleia/internal/domain/attachment"
	"github.com/easycraft/kleia/internal/ports"
)

// attachmentsFile holds the limits on attachments (E17-1), in megabytes
// (MiB) for sizes, and the text budget (E17-9) in kilobytes (KiB) of
// decoded text, and the length in characters above which a pasted text is
// attached as a file (E17-6), and the page limit of a PDF (E17-10), and the
// rows of a sheet the model reads (E17-11), and the duration limit of an
// audio or a video in minutes (E17-13). A missing key keeps its default.
type attachmentsFile struct {
	MaxFileMB    *int `yaml:"max_file_mb,omitempty"`
	MaxFiles     *int `yaml:"max_files,omitempty"`
	MaxMessageMB *int `yaml:"max_message_mb,omitempty"`
	MaxTextKB    *int `yaml:"max_text_kb,omitempty"`
	PasteChars   *int `yaml:"paste_text_chars,omitempty"`
	MaxPDFPages  *int `yaml:"max_pdf_pages,omitempty"`
	MaxSheetRows *int `yaml:"max_sheet_rows,omitempty"`
	MaxAudioMin  *int `yaml:"max_audio_minutes,omitempty"`
}

const (
	mib = 1 << 20
	kib = 1 << 10
)

// limits validates the limits: each one given is a positive whole number.
func (a *attachmentsFile) limits(add func(format string, args ...any)) ports.AttachmentLimits {
	out := attachment.DefaultLimits()
	if a == nil {
		return out
	}
	positive := func(key string, v *int) (int, bool) {
		if v == nil {
			return 0, false
		}
		if *v <= 0 {
			add("attachments.%s: must be a positive whole number", key)
			return 0, false
		}
		return *v, true
	}
	if v, ok := positive("max_file_mb", a.MaxFileMB); ok {
		out.MaxFileBytes = int64(v) * mib
	}
	if v, ok := positive("max_files", a.MaxFiles); ok {
		out.MaxCount = v
	}
	if v, ok := positive("max_message_mb", a.MaxMessageMB); ok {
		out.MaxMessageBytes = int64(v) * mib
	}
	if v, ok := positive("max_text_kb", a.MaxTextKB); ok {
		out.MaxTextBytes = int64(v) * kib
	}
	if v, ok := positive("paste_text_chars", a.PasteChars); ok {
		out.PasteTextChars = v
	}
	if v, ok := positive("max_pdf_pages", a.MaxPDFPages); ok {
		out.MaxPDFPages = v
	}
	if v, ok := positive("max_sheet_rows", a.MaxSheetRows); ok {
		out.MaxSheetRows = v
	}
	if v, ok := positive("max_audio_minutes", a.MaxAudioMin); ok {
		out.MaxAudioDuration = time.Duration(v) * time.Minute
	}
	return out
}

// attachmentsToFile writes the limits that differ from the defaults; nil
// when none does.
func attachmentsToFile(l ports.AttachmentLimits) *attachmentsFile {
	d := attachment.DefaultLimits()
	var f attachmentsFile
	set := false
	if l.MaxFileBytes > 0 && l.MaxFileBytes != d.MaxFileBytes {
		v := int(max(l.MaxFileBytes/mib, 1))
		f.MaxFileMB, set = &v, true
	}
	if l.MaxCount > 0 && l.MaxCount != d.MaxCount {
		v := l.MaxCount
		f.MaxFiles, set = &v, true
	}
	if l.MaxMessageBytes > 0 && l.MaxMessageBytes != d.MaxMessageBytes {
		v := int(max(l.MaxMessageBytes/mib, 1))
		f.MaxMessageMB, set = &v, true
	}
	if l.MaxTextBytes > 0 && l.MaxTextBytes != d.MaxTextBytes {
		v := int(max(l.MaxTextBytes/kib, 1))
		f.MaxTextKB, set = &v, true
	}
	if l.PasteTextChars > 0 && l.PasteTextChars != d.PasteTextChars {
		v := l.PasteTextChars
		f.PasteChars, set = &v, true
	}
	if l.MaxPDFPages > 0 && l.MaxPDFPages != d.MaxPDFPages {
		v := l.MaxPDFPages
		f.MaxPDFPages, set = &v, true
	}
	if l.MaxSheetRows > 0 && l.MaxSheetRows != d.MaxSheetRows {
		v := l.MaxSheetRows
		f.MaxSheetRows, set = &v, true
	}
	if l.MaxAudioDuration > 0 && l.MaxAudioDuration != d.MaxAudioDuration {
		v := int(max(l.MaxAudioDuration/time.Minute, 1))
		f.MaxAudioMin, set = &v, true
	}
	if !set {
		return nil
	}
	return &f
}

// nativeAttachments reads the native_attachments of a provider: the kinds a
// model can read natively, image and pdf. nil when the key is absent (the
// server's report applies); an empty list declares that no kind is read.
func nativeAttachments(kinds *[]string, unknown func(kind string)) []ports.AttachmentKind {
	if kinds == nil {
		return nil
	}
	out := []ports.AttachmentKind{}
	for _, k := range *kinds {
		switch kind := ports.AttachmentKind(k); kind {
		case ports.AttachmentImage, ports.AttachmentPDF:
			out = append(out, kind)
		default:
			unknown(k)
		}
	}
	return out
}

// nativeAttachmentsToFile writes the native_attachments of a provider.
func nativeAttachmentsToFile(kinds []ports.AttachmentKind) *[]string {
	if kinds == nil {
		return nil
	}
	out := []string{}
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return &out
}
