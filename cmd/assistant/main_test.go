package main

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/modules/askuser"
	"github.com/easycraft/kleia/internal/modules/memory"
	"github.com/easycraft/kleia/internal/ports"
)

// The core tools are Automatic by default; a rule of the user wins.
func TestCorePolicyDefaults(t *testing.T) {
	p, err := corePolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{askuser.Name, memory.SaveName, memory.SearchName} {
		if got := p.Level(tool).Level; got != ports.LevelAuto {
			t.Errorf("%s: level %s, want auto by default", tool, got)
		}
	}
	if got := p.Level("websearch.search").Level; got != policy.DefaultLevel {
		t.Errorf("websearch.search: level %s, want the default", got)
	}
	p, err = corePolicy([]ports.PermissionRule{{Pattern: "memory.*", Level: ports.LevelConfirm}})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Level(memory.SaveName).Level; got != ports.LevelConfirm {
		t.Errorf("memory.save with the user's rule memory.*: level %s, want confirm", got)
	}
}
