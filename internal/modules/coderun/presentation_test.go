package coderun_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/ports/codetest"
)

func TestTheSpecTeachesThePresentation(t *testing.T) {
	description := coderun.New(&codetest.Engine{}).Spec().Description
	for _, want := range []string{
		"python-pptx", `Presentation("/in/<name>.pptx")`, "presentationml.template.main+xml", "drop_rel",
		"prs.slide_layouts", "slide.placeholders[idx]", "slide.shapes.title",
		"auto_size = MSO_AUTO_SIZE.NONE", "titles included", "paragraph.level",
		"add_textbox", "add_chart", "add_table", "no left, top, width or height",
		"ChartPlaceholder(placeholder._element, placeholder._parent).insert_chart", "CategoryChartData",
		"TablePlaceholder", "insert_table(rows, cols)", "PicturePlaceholder", "picture placeholder",
		"One idea per slide", "split that slide", "another layout", "nothing was written",
		`Presentation("/in/<name>")`, "artifact.create", "artifact.update", "speaker notes",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("code.run's description lacks %q", want)
		}
	}
}
