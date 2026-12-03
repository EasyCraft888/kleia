package coderun_test

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/ports/codetest"
)

func TestTheSpecTeachesTheWordDocument(t *testing.T) {
	description := coderun.New(&codetest.Engine{}).Spec().Description
	for _, want := range []string{
		"add_heading(text, level)", `"List Bullet"`, `"List Number"`, `"Table Grid"`, ".bold = True",
		`docx.Document("/in/<name>")`, "artifact.create", "artifact.update", "tracked changes",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("code.run's description lacks %q", want)
		}
	}
}
