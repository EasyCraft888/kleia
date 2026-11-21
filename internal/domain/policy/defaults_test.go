package policy_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func TestWithDefaults(t *testing.T) {
	ask := ports.PermissionRule{Pattern: "core.ask_user", Level: ports.LevelAuto}
	cases := []struct {
		rules []ports.PermissionRule
		want  ports.PermissionLevel
	}{
		{nil, ports.LevelAuto},
		{[]ports.PermissionRule{{Pattern: "files.*", Level: ports.LevelForbidden}}, ports.LevelAuto},
		{[]ports.PermissionRule{{Pattern: "*", Level: ports.LevelForbidden}}, ports.LevelForbidden},
		{[]ports.PermissionRule{{Pattern: "core.*", Level: ports.LevelConfirm}}, ports.LevelConfirm},
		{[]ports.PermissionRule{{Pattern: "core.ask_user", Level: ports.LevelForbidden}}, ports.LevelForbidden},
	}
	for _, c := range cases {
		p, err := policy.WithDefaults(c.rules, ask)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Level("core.ask_user").Level; got != c.want {
			t.Errorf("%v: %s, want %s", c.rules, got, c.want)
		}
	}
	if _, err := policy.WithDefaults([]ports.PermissionRule{{Pattern: "x*y", Level: ports.LevelAuto}}, ask); err == nil {
		t.Error("invalid rule accepted")
	}
}
