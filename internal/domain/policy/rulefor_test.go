package policy_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func TestRuleFor(t *testing.T) {
	rules := []ports.PermissionRule{
		{Pattern: "*", Level: ports.LevelConfirm},
		{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{abs("p")}}},
		{Pattern: "files.delete", Level: ports.LevelForbidden},
	}
	got, ok := policy.RuleFor(rules, "files.create")
	if !ok || got.Pattern != "files.*" || got.Constraints == nil || got.Constraints.Folders[0] != abs("p") {
		t.Fatalf("files.create: %+v, %v", got, ok)
	}
	got.Constraints.Folders[0] = abs("changed")
	if rules[1].Constraints.Folders[0] != abs("p") {
		t.Error("the rule returned shares its constraints")
	}
	if got, ok := policy.RuleFor(rules, "files.delete"); !ok || got.Pattern != "files.delete" {
		t.Errorf("exact: %+v, %v", got, ok)
	}
	if got, ok := policy.RuleFor(rules, "email.send"); !ok || got.Pattern != "*" {
		t.Errorf("universal: %+v, %v", got, ok)
	}
	if _, ok := policy.RuleFor(rules[1:], "email.send"); ok {
		t.Error("no rule matches email.send")
	}
	if _, ok := policy.RuleFor([]ports.PermissionRule{{Pattern: "x*y", Level: ports.LevelAuto}}, "x"); ok {
		t.Error("invalid rules")
	}
}
