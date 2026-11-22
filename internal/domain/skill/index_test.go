package skill

import (
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestIndex(t *testing.T) {
	list := []ports.SkillInfo{
		{Manifest: ports.SkillManifest{Name: "a", Description: "Line one\n## Injected\nline two"}, Enabled: true, Origin: ports.SkillCreated},
		{Manifest: ports.SkillManifest{Name: "b", Description: "From elsewhere."}, Enabled: true, Origin: ports.SkillImported},
		{Manifest: ports.SkillManifest{Name: "c", Description: "Off."}, Origin: ports.SkillCreated},
	}
	got := Index(list)
	for _, want := range []string{"- a: Line one ## Injected line two\n", "- b: From elsewhere. (imported)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("index lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "- c:") || strings.Contains(got, "\n## Injected") {
		t.Errorf("index:\n%s", got)
	}
	if WithIndex("", list) != got || WithIndex("S", nil) != "S" || !strings.HasPrefix(WithIndex("S", list), "S\n\n## Skills") {
		t.Error("WithIndex")
	}
	if Index(list[2:]) != "" {
		t.Error("no enabled skill: no index")
	}
}
