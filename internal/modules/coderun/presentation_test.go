package coderun_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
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
		"One idea per slide", "title on one line", "shorten it to one line", "split that slide", "another layout", "nothing was written",
		`Presentation("/in/<name>")`, "artifact.create", "artifact.update", "speaker notes",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("code.run's description lacks %q", want)
		}
	}
}

// The default presentation template of the settings (F7-10): code.run's
// description, read again at each tool listing, gives the model its path
// while it lies in the allowed folders and exists; otherwise it says why it
// cannot be used and to use python-pptx's default; nothing without one.
func TestTheDescriptionFollowsThePresentationTemplate(t *testing.T) {
	root := t.TempDir()
	projects := filepath.Join(root, "Projects")
	if err := os.MkdirAll(projects, 0o700); err != nil {
		t.Fatal(err)
	}
	template := filepath.Join(projects, "brand.potx")
	if err := os.WriteFile(template, []byte("template"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := ports.Settings{AllowedFolders: []string{projects}}
	handler := coderun.New(&codetest.Engine{}).WithFiles(files.Deps{Settings: func() ports.Settings { return settings }}, nil)
	static := handler.Spec().Description

	if got := handler.Describe(); got != static {
		t.Errorf("without a template, the description changed: %q", strings.TrimPrefix(got, static))
	}

	settings.PresentationTemplate = template
	if got := handler.Describe(); !strings.Contains(got, "the user's default presentation template is "+template+"; when making a presentation, give its path in inputs") {
		t.Errorf("set: %q", strings.TrimPrefix(got, static))
	}

	settings.AllowedFolders = []string{filepath.Join(root, "Other")}
	got := handler.Describe()
	if !strings.Contains(got, "the configured presentation template "+template+" is outside the allowed folders") ||
		!strings.Contains(got, "use python-pptx's default") || strings.Contains(got, "the user's default presentation template") {
		t.Errorf("outside the allowed folders: %q", strings.TrimPrefix(got, static))
	}

	settings.AllowedFolders = []string{projects}
	if err := os.Remove(template); err != nil {
		t.Fatal(err)
	}
	got = handler.Describe()
	if !strings.Contains(got, "the configured presentation template "+template+" is missing") ||
		!strings.Contains(got, "use python-pptx's default") || strings.Contains(got, "the user's default presentation template") {
		t.Errorf("missing: %q", strings.TrimPrefix(got, static))
	}

	if got := coderun.New(&codetest.Engine{}).Describe(); !strings.HasPrefix(got, "Run Python 3 code") || strings.Contains(got, "presentation template") {
		t.Errorf("without files: %q", got)
	}
}
