package policy_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func rules(pairs ...string) []ports.PermissionRule {
	var out []ports.PermissionRule
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, ports.PermissionRule{Pattern: pairs[i], Level: ports.PermissionLevel(pairs[i+1])})
	}
	return out
}

func TestMostSpecificRuleWins(t *testing.T) {
	p, err := policy.New(rules(
		"*", "forbidden",
		"files.*", "auto",
		"files.trash.*", "forbidden",
		"files.delete", "confirm",
		"email.send", "confirm",
	))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		tool    string
		level   ports.PermissionLevel
		pattern string
	}{
		{"files.read", ports.LevelAuto, "files.*"},
		{"files.delete", ports.LevelConfirm, "files.delete"},
		{"files.trash.empty", ports.LevelForbidden, "files.trash.*"},
		{"email.send", ports.LevelConfirm, "email.send"},
		{"email.read", ports.LevelForbidden, "*"},
		{"filesystem.read", ports.LevelForbidden, "*"}, // files.* does not target filesystem.*
	}
	for _, c := range cases {
		got := p.Level(c.tool)
		if got.Level != c.level || got.Pattern != c.pattern {
			t.Errorf("%s: %+v, want %s by %q", c.tool, got, c.level, c.pattern)
		}
	}
}

func TestRuleOrderDoesNotMatter(t *testing.T) {
	a, _ := policy.New(rules("files.*", "auto", "files.delete", "forbidden"))
	b, _ := policy.New(rules("files.delete", "forbidden", "files.*", "auto"))
	for _, tool := range []string{"files.delete", "files.read"} {
		if a.Level(tool) != b.Level(tool) {
			t.Errorf("%s: result depends on the order of the rules", tool)
		}
	}
}

func TestToolWithoutRuleIsConfirm(t *testing.T) {
	p, err := policy.New(rules("files.*", "auto"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"docker.list_containers", "notes.create"} {
		if got := p.Level(tool); got.Level != ports.LevelConfirm || got.Pattern != "" {
			t.Errorf("%s: %+v, want confirm without a rule", tool, got)
		}
	}
	var none *policy.Policy
	if got := none.Level("files.delete"); got.Level != ports.LevelConfirm {
		t.Errorf("nil policy: %+v", got)
	}
	empty, _ := policy.New(nil)
	if got := empty.Level("files.delete"); got.Level != ports.LevelConfirm {
		t.Errorf("empty policy: %+v", got)
	}
}

func TestForbidden(t *testing.T) {
	p, _ := policy.New(rules("email.*", "forbidden", "email.read", "auto"))
	if !p.Forbidden("email.send") || p.Forbidden("email.read") || p.Forbidden("files.read") {
		t.Error("Forbidden inconsistent with Level")
	}
}

func TestInvalidRulesRejected(t *testing.T) {
	cases := map[string][]ports.PermissionRule{
		"empty pattern":          rules("", "auto"),
		"wildcard in the middle": rules("files.*.read", "auto"),
		"wildcard without dot":   rules("files*", "auto"),
		"name without prefix":    rules("delete", "auto"),
		"uppercase":              rules("Files.delete", "auto"),
		"unknown level":          rules("files.delete", "always"),
		"empty level":            rules("files.delete", ""),
		"duplicate rule":         rules("files.*", "auto", "files.*", "confirm"),
	}
	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := policy.New(r); err == nil {
				t.Error("invalid rule accepted")
			}
		})
	}
}
