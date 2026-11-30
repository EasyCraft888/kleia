package yamlconfig_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestAttachmentLimits(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\nattachments:\n  max_files: 4\n"))
	want := ports.AttachmentLimits{MaxFileBytes: 32 << 20, MaxCount: 4, MaxMessageBytes: 64 << 20, MaxTextBytes: 200 << 10, PasteTextChars: 5000, MaxPDFPages: 500, MaxSheetRows: 1000, MaxAudioDuration: time.Hour}
	if len(problems) > 0 || settings.Attachments != want {
		t.Errorf("limits %+v, problems %v", settings.Attachments, problems)
	}
	if defaults := yamlconfig.Defaults().Attachments; defaults.MaxFileBytes != 32<<20 || defaults.MaxCount != 10 || defaults.MaxMessageBytes != 64<<20 || defaults.MaxTextBytes != 200<<10 || defaults.PasteTextChars != 5000 || defaults.MaxPDFPages != 500 || defaults.MaxSheetRows != 1000 || defaults.MaxAudioDuration != time.Hour {
		t.Errorf("defaults %+v", defaults)
	}
}

func TestInvalidAttachmentLimits(t *testing.T) {
	_, problems := yamlconfig.Parse([]byte("version: 1\nattachments:\n  max_file_mb: 0\n  max_files: -1\n  max_message_mb: -2\n  max_text_kb: 0\n  paste_text_chars: -5\n  max_pdf_pages: 0\n  max_sheet_rows: -3\n  max_audio_minutes: 0\n"))
	if len(problems) != 8 {
		t.Fatalf("problems %v", problems)
	}
	for i, key := range []string{"max_file_mb", "max_files", "max_message_mb", "max_text_kb", "paste_text_chars", "max_pdf_pages", "max_sheet_rows", "max_audio_minutes"} {
		if !strings.Contains(problems[i], key) {
			t.Errorf("problem %q, want %s", problems[i], key)
		}
	}
}

// Only the limits that differ from the defaults are written, and they read
// back the same.
func TestAttachmentLimitsRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "attachments") {
		t.Errorf("defaults written:\n%s", data)
	}
	settings.Attachments = ports.AttachmentLimits{MaxFileBytes: 5 << 20, MaxCount: 3, MaxMessageBytes: 8 << 20, MaxTextBytes: 64 << 10, PasteTextChars: 800, MaxPDFPages: 40, MaxSheetRows: 250, MaxAudioDuration: 15 * time.Minute}
	if data, err = yamlconfig.Marshal(settings); err != nil {
		t.Fatal(err)
	}
	back, problems := yamlconfig.Parse(data)
	if len(problems) > 0 || back.Attachments != settings.Attachments {
		t.Errorf("read back %+v, problems %v\n%s", back.Attachments, problems, data)
	}
}

// native_attachments reads back the same: absent, empty (no kind) or set.
func TestNativeAttachmentsRoundTrip(t *testing.T) {
	for _, kinds := range [][]ports.AttachmentKind{nil, {}, {ports.AttachmentImage, ports.AttachmentPDF}} {
		settings := yamlconfig.Defaults()
		settings.Providers = []ports.ProviderConfig{{ID: "ollama", Kind: "openai", BaseURL: "http://localhost:11434/v1", NativeAttachments: kinds}}
		data, err := yamlconfig.Marshal(settings)
		if err != nil {
			t.Fatal(err)
		}
		back, problems := yamlconfig.Parse(data)
		got := back.Providers[0].NativeAttachments
		if len(problems) > 0 || (got == nil) != (kinds == nil) || !slices.Equal(got, kinds) {
			t.Errorf("%v read back %v, problems %v\n%s", kinds, got, problems, data)
		}
		if clone := back.Clone().Providers[0].NativeAttachments; (clone == nil) != (kinds == nil) {
			t.Errorf("%v cloned as %v", kinds, clone)
		}
	}
}
