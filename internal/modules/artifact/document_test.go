package artifact_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/artifact"
)

func TestTheToolsTeachTheWordDocument(t *testing.T) {
	descriptions := map[string]string{}
	for _, tool := range artifact.Handlers(artifact.Deps{}) {
		descriptions[tool.Spec().Name] = tool.Spec().Description
	}
	for name, want := range map[string]string{
		artifact.CreateName: "python-docx",
		artifact.UpdateName: "docx.Document",
	} {
		if !strings.Contains(descriptions[name], want) {
			t.Errorf("%s's description lacks %q", name, want)
		}
	}
}
