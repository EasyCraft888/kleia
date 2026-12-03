package yamlconfig_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/appdirs"
)

// The artifacts folder (ADR 0088): Kleia in the Documents folder unless the
// user chose another; the default is never written to the file.
func TestArtifactsFolder(t *testing.T) {
	if got := yamlconfig.Defaults().ArtifactsFolder; got != appdirs.ArtifactsFolder() {
		t.Errorf("first install: %q", got)
	}
	if got := yamlconfig.SafeSettings().ArtifactsFolder; got != "" {
		t.Errorf("safe mode allows %q", got)
	}
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) > 0 || settings.ArtifactsFolder != appdirs.ArtifactsFolder() {
		t.Errorf("absent: %q %v", settings.ArtifactsFolder, problems)
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil || strings.Contains(string(data), "artifacts_folder") {
		t.Errorf("the default was written: %s %v", data, err)
	}
	settings, problems = yamlconfig.Parse([]byte("version: 1\nartifacts_folder: /work/Made by Kleia\n"))
	if len(problems) > 0 || settings.ArtifactsFolder != "/work/Made by Kleia" {
		t.Errorf("chosen: %q %v", settings.ArtifactsFolder, problems)
	}
	data, err = yamlconfig.Marshal(settings)
	if err != nil || !strings.Contains(string(data), "artifacts_folder: /work/Made by Kleia") {
		t.Errorf("the choice was not written: %s %v", data, err)
	}
}

// The default presentation template (F7-10): absent, none; a .pptx or .potx
// is kept and written back; anything else makes the file invalid.
func TestPresentationTemplate(t *testing.T) {
	settings, problems := yamlconfig.Parse([]byte("version: 1\n"))
	if len(problems) > 0 || settings.PresentationTemplate != "" {
		t.Errorf("absent: %q %v", settings.PresentationTemplate, problems)
	}
	settings, problems = yamlconfig.Parse([]byte("version: 1\npresentation_template: /work/brand.POTX\n"))
	if len(problems) > 0 || settings.PresentationTemplate != "/work/brand.POTX" {
		t.Errorf("chosen: %q %v", settings.PresentationTemplate, problems)
	}
	data, err := yamlconfig.Marshal(settings)
	if err != nil || !strings.Contains(string(data), "presentation_template: /work/brand.POTX") {
		t.Errorf("the choice was not written: %s %v", data, err)
	}
	if _, problems = yamlconfig.Parse([]byte("version: 1\npresentation_template: /work/notes.txt\n")); len(problems) == 0 {
		t.Error("a file that is not a presentation was accepted")
	}
}
