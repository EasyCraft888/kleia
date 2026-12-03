package artifact_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/artifact"
)

func TestTheToolsTeachThePresentation(t *testing.T) {
	descriptions := map[string]string{}
	for _, tool := range artifact.Handlers(artifact.Deps{}) {
		descriptions[tool.Spec().Name] = tool.Spec().Description
	}
	for name, wants := range map[string][]string{
		artifact.CreateName: {"python-pptx", "layout of the template", ".potx", "placeholder", "never shrunk", ".pptx",
			"nothing is written", "split that slide or use another layout"},
		artifact.UpdateName: {"pptx.Presentation", "checked as a new one is", "unchanged"},
	} {
		for _, want := range wants {
			if !strings.Contains(descriptions[name], want) {
				t.Errorf("%s's description lacks %q", name, want)
			}
		}
	}
}
