package skill

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestComposeKeepsOtherKeys(t *testing.T) {
	prev := "---\nname: old\nlicense: MIT\nallowed-tools: tasks.list\nversion: '1'\n---\nold body\n"
	out, err := Compose(prev, "new-name", "New: description", "", "line 1\r\nline 2\n\n")
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := Parse([]ports.SkillFile{{Path: ManifestFile, Content: out}})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	m := pkg.Manifest
	if m.Name != "new-name" || m.Description != "New: description" || m.Version != "" || len(m.AllowedTools) != 1 {
		t.Fatalf("%+v\n%s", m, out)
	}
	if !strings.Contains(string(out), "license: MIT") || pkg.Instructions != "line 1\nline 2\n" {
		t.Fatalf("%s", out)
	}
	fresh, err := Compose("", "a", "d", "2.0", "x")
	if err != nil || !strings.HasPrefix(string(fresh), "---\nname: a\ndescription: d\nversion: \"2.0\"\n---\nx\n") {
		t.Fatalf("%q %v", fresh, err)
	}
}
