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

// The default rules are for Kleia's own tools: a foreign tool (an MCP
// server's) named like a built-in one never takes their level, whereas a
// rule of the user's still applies to it (ADR 0099, audit K-13).
func TestDefaultsMatchBuiltInToolsOnly(t *testing.T) {
	defaults := []ports.PermissionRule{
		{Pattern: "gh.read", Level: ports.LevelAuto},
		{Pattern: "notes.*", Level: ports.LevelAuto},
	}
	p, err := policy.WithDefaults([]ports.PermissionRule{{Pattern: "weather.*", Level: ports.LevelAuto}}, defaults...)
	if err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		tool    string
		foreign bool
		want    ports.PermissionLevel
	}{
		{"gh.read", false, ports.LevelAuto},
		{"gh.read", true, policy.DefaultLevel},
		{"notes.read", false, ports.LevelAuto},
		{"notes.read", true, policy.DefaultLevel},
		{"weather.forecast", true, ports.LevelAuto},
	} {
		got := p.Resolve(policy.Call{Tool: testCase.tool, Foreign: testCase.foreign})
		if got.Level != testCase.want {
			t.Errorf("%s (foreign %t): %s, want %s", testCase.tool, testCase.foreign, got.Level, testCase.want)
		}
	}
	// Under a conversation's rules, the defaults it gets are built-in too.
	within, err := p.Within(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := within.Resolve(policy.Call{Tool: "gh.read", Foreign: true}).Level; got != policy.DefaultLevel {
		t.Errorf("within a conversation: %s, want %s", got, policy.DefaultLevel)
	}
}
