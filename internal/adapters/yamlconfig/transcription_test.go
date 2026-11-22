package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/ports"
)

func TestTranscriptionDefaultsAreAutomaticAndSmall(t *testing.T) {
	s, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) != 0 || s.Transcription != (ports.TranscriptionSettings{ModelSize: "small"}) {
		t.Fatalf("%v %+v", problems, s.Transcription)
	}
	data, _ := yamlconfig.Marshal(yamlconfig.Defaults())
	if strings.Contains(string(data), "transcription") {
		t.Errorf("default settings:\n%s", data)
	}
}

func TestTranscriptionRoundTrip(t *testing.T) {
	s := yamlconfig.Defaults()
	s.Transcription = ports.TranscriptionSettings{Language: "fr", ModelSize: "medium"}
	data, err := yamlconfig.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got, problems := yamlconfig.Parse(data)
	if len(problems) != 0 || got.Transcription != s.Transcription {
		t.Fatalf("%v %+v\n%s", problems, got.Transcription, data)
	}
	clone := got.Clone()
	clone.Transcription.Language = "de"
	if got.Transcription.Language != "fr" {
		t.Error("Clone shares the transcription settings")
	}
	// Only a language: the size stays the default.
	got, problems = yamlconfig.Parse([]byte("version: 1\ntranscription:\n  language: es\n"))
	if len(problems) != 0 || got.Transcription != (ports.TranscriptionSettings{Language: "es", ModelSize: "small"}) {
		t.Errorf("%v %+v", problems, got.Transcription)
	}
}

func TestTranscriptionValidation(t *testing.T) {
	for name, yaml := range map[string]string{
		"language name":   "transcription:\n  language: french\n",
		"upper language":  "transcription:\n  language: FR\n",
		"unknown size":    "transcription:\n  model_size: huge\n",
		"large not known": "transcription:\n  model_size: large\n",
	} {
		if _, problems := yamlconfig.Parse([]byte("version: 1\n" + yaml)); len(problems) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}
