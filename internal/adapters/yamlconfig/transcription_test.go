package yamlconfig_test

import (
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscriptionDefaultsAreNoChoiceAndAutomatic(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || settings.Transcription != (ports.TranscriptionSettings{}) {
		t.Fatalf("%v %+v", problems, settings.Transcription)
	}
	data, _ := yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "transcription") {
		t.Errorf("default settings:\n%s", data)
	}
}

func TestTranscriptionRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Transcription = ports.TranscriptionSettings{Language: "fr"}
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Transcription != settings.Transcription {
		t.Fatalf("%v %+v\n%s", problems, got.Transcription, data)
	}
	clone := got.Clone()
	clone.Transcription.Language = "de"
	if got.Transcription.Language != "fr" {
		t.Error("Clone shares the transcription settings")
	}
}

// The size of the removed local speech model (E38-16): any value loads,
// is ignored, and is not written back.
func TestTranscriptionModelSizeIsReadAndIgnored(t *testing.T) {
	for _, size := range []string{"small", "huge"} {
		got, problems := yamlconfig.Parse([]byte("version: 1\ntranscription:\n  language: es\n  model_size: " + size + "\n"))
		if len(problems) != 0 || got.Transcription != (ports.TranscriptionSettings{Language: "es"}) {
			t.Fatalf("%s: %v %+v", size, problems, got.Transcription)
		}
		data, err := yamlconfig.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "model_size") {
			t.Errorf("%s: written back:\n%s", size, data)
		}
	}
}

func TestTranscriptionValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"language name":  "transcription:\n  language: french\n",
		"upper language": "transcription:\n  language: FR\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The transcription choice (E38-3): the provider, its model, its upload
// limit and the consent round-trip; the provider is not checked against
// the providers at load.
func TestTranscriptionChoiceRoundTrip(t *testing.T) {
	settings := yamlconfig.Defaults()
	settings.Providers = []ports.ProviderConfig{{ID: "lan", Kind: "openai", BaseURL: "http://192.168.1.20:8000/v1", Trusted: true}}
	settings.Transcription.CapabilityChoice = ports.CapabilityChoice{Provider: "openai", Model: "whisper-1"}
	settings.Transcription.MaxUploadMiB = 50
	settings.Transcription.ConsentedAt = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	settings.Transcription.ConsentedTo = "https://api.openai.com/v1"
	data, err := yamlconfig.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"provider: openai", "model: whisper-1", "max_upload_mib: 50", "consented_at: \"2026-11-26T09:00:00Z\"", "trusted: true", "consented_to: https://api.openai.com/v1"} {
		if !strings.Contains(string(data), key) {
			t.Errorf("no %q in:\n%s", key, data)
		}
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Transcription != settings.Transcription || !got.Providers[0].Trusted {
		t.Fatalf("%v %+v\n%s", problems, got.Transcription, data)
	}
	if got.Transcription.UploadLimitMiB() != 50 || (ports.TranscriptionSettings{}).UploadLimitMiB() != 25 {
		t.Error("upload limit")
	}
}

func TestTranscriptionChoiceValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"negative limit": "transcription:\n  max_upload_mib: -1\n",
		"consent date":   "transcription:\n  provider: openai\n  consented_at: yesterday\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}
