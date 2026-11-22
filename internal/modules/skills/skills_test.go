package skills

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/ports"
)

type store struct {
	ports.SkillStore
	skill ports.Skill
	err   error
}

func (s store) Get(context.Context, string) (ports.Skill, error) { return s.skill, s.err }

func TestRun(t *testing.T) {
	h := New(store{skill: ports.Skill{SkillInfo: ports.SkillInfo{Manifest: ports.SkillManifest{Name: "a"}, Enabled: true, Origin: ports.SkillCreated}, Instructions: "Do.\n"}})
	if h.Spec().Name != Name || h.Effects().Impact != command.ReadOnly || len(Defaults()) != 1 {
		t.Fatal("spec")
	}
	out, err := h.Run(context.Background(), json.RawMessage(`{"name":"a"}`))
	if err != nil || out.Text != "# Skill a\n\nDo.\n" {
		t.Fatalf("%q %v", out.Text, err)
	}
	var d Data
	if err := json.Unmarshal(out.Data, &d); err != nil || d.Name != "a" || d.Origin != ports.SkillCreated {
		t.Fatalf("%s %v", out.Data, err)
	}
	if _, err := h.Run(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if _, err := New(store{err: boom}).Run(context.Background(), json.RawMessage(`{"name":"a"}`)); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestImportedSkillIsExternal(t *testing.T) {
	s := ports.Skill{
		SkillInfo: ports.SkillInfo{Manifest: ports.SkillManifest{Name: "a"}, Enabled: true, Origin: ports.SkillImported},
		Files:     []ports.SkillFile{{Path: "r.md", Content: []byte("r")}},
	}
	for _, args := range []string{`{"name":"a"}`, `{"name":"a","resource":"r.md"}`} {
		out, err := New(store{skill: s}).Run(context.Background(), json.RawMessage(args))
		if err != nil || !out.External {
			t.Fatalf("%s: external %v, %v", args, out.External, err)
		}
	}
}
