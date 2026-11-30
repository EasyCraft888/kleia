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
func (attachments *attachmentsFile) limits(add func(format string, arguments ...any)) ports.AttachmentLimits {
	out := attachment.DefaultLimits()
	if attachments == nil {
		return out
	}
	positive := func(key string, value *int) (int, bool) {
		if value == nil {
			return 0, false
		}
		if *value <= 0 {
			add("attachments.%s: must be a positive whole number", key)
			return 0, false
		}
		return *value, true
	}
	if value, ok := positive("max_file_mb", attachments.MaxFileMB); ok {
		out.MaxFileBytes = int64(value) * mib
	}
	if value, ok := positive("max_files", attachments.MaxFiles); ok {
		out.MaxCount = value
	}
	if value, ok := positive("max_message_mb", attachments.MaxMessageMB); ok {
		out.MaxMessageBytes = int64(value) * mib
	}
	if value, ok := positive("max_text_kb", attachments.MaxTextKB); ok {
		out.MaxTextBytes = int64(value) * kib
	}
	if value, ok := positive("paste_text_chars", attachments.PasteChars); ok {
		out.PasteTextChars = value
	}
	if value, ok := positive("max_pdf_pages", attachments.MaxPDFPages); ok {
		out.MaxPDFPages = value
	}
	if value, ok := positive("max_sheet_rows", attachments.MaxSheetRows); ok {
		out.MaxSheetRows = value
	}
	if value, ok := positive("max_audio_minutes", attachments.MaxAudioMin); ok {
		out.MaxAudioDuration = time.Duration(value) * time.Minute
	}
	return out
}

// attachmentsToFile writes the limits that differ from the defaults; nil
// when none does.
func attachmentsToFile(limits ports.AttachmentLimits) *attachmentsFile {
	defaults := attachment.DefaultLimits()
	var attachments attachmentsFile
	set := false
	if limits.MaxFileBytes > 0 && limits.MaxFileBytes != defaults.MaxFileBytes {
		value := int(max(limits.MaxFileBytes/mib, 1))
		attachments.MaxFileMB, set = &value, true
	}
	if limits.MaxCount > 0 && limits.MaxCount != defaults.MaxCount {
		value := limits.MaxCount
		attachments.MaxFiles, set = &value, true
	}
	if limits.MaxMessageBytes > 0 && limits.MaxMessageBytes != defaults.MaxMessageBytes {
		value := int(max(limits.MaxMessageBytes/mib, 1))
		attachments.MaxMessageMB, set = &value, true
	}
	if limits.MaxTextBytes > 0 && limits.MaxTextBytes != defaults.MaxTextBytes {
		value := int(max(limits.MaxTextBytes/kib, 1))
		attachments.MaxTextKB, set = &value, true
	}
	if limits.PasteTextChars > 0 && limits.PasteTextChars != defaults.PasteTextChars {
		value := limits.PasteTextChars
		attachments.PasteChars, set = &value, true
	}
	if limits.MaxPDFPages > 0 && limits.MaxPDFPages != defaults.MaxPDFPages {
		value := limits.MaxPDFPages
		attachments.MaxPDFPages, set = &value, true
	}
	if limits.MaxSheetRows > 0 && limits.MaxSheetRows != defaults.MaxSheetRows {
		value := limits.MaxSheetRows
		attachments.MaxSheetRows, set = &value, true
	}
	if limits.MaxAudioDuration > 0 && limits.MaxAudioDuration != defaults.MaxAudioDuration {
		value := int(max(limits.MaxAudioDuration/time.Minute, 1))
		attachments.MaxAudioMin, set = &value, true
	}
	if !set {
		return nil
	}
	return &attachments
}

// nativeAttachments reads the native_attachments of a provider: the kinds a
// model can read natively, image and pdf. nil when the key is absent (the
// server's report applies); an empty list declares that no kind is read.
func nativeAttachments(kinds *[]string, unknown func(kind string)) []ports.AttachmentKind {
	if kinds == nil {
		return nil
	}
	out := []ports.AttachmentKind{}
	for _, name := range *kinds {
		switch kind := ports.AttachmentKind(name); kind {
		case ports.AttachmentImage, ports.AttachmentPDF:
			out = append(out, kind)
		default:
			unknown(name)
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
	for _, kind := range kinds {
		out = append(out, string(kind))
	}
	return &out
}
