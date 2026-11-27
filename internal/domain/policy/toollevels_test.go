package policy_test

import (
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func TestAllowedLevelsAreNeverLooserThanTheCeiling(t *testing.T) {
	cases := map[ports.PermissionLevel][]ports.PermissionLevel{
		ports.LevelAuto:      {ports.LevelAuto, ports.LevelConfirm, ports.LevelForbidden},
		ports.LevelConfirm:   {ports.LevelConfirm, ports.LevelForbidden},
		ports.LevelForbidden: {ports.LevelForbidden},
	}
	for ceiling, want := range cases {
		if got := policy.AllowedLevels(ceiling); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", ceiling, got, want)
		}
	}
}

func TestToolLevelsOfAConversation(t *testing.T) {
	user := ceiling(t, "notes.*", "auto", "email.send", "forbidden")
	got, err := user.ToolLevels(rules("notes.delete", "forbidden", "notes.*", "auto", "email.send", "auto"), true,
		[]string{"core.ask_user", "email.send", "files.delete", "notes.delete", "notes.read"})
	if err != nil {
		t.Fatal(err)
	}
	want := []policy.ToolLevel{
		{Tool: "core.ask_user", Level: ports.LevelAuto, Default: ports.LevelAuto, Allowed: policy.AllowedLevels(ports.LevelAuto)},
		{Tool: "email.send", Level: ports.LevelForbidden, Default: ports.LevelForbidden, Allowed: []ports.PermissionLevel{ports.LevelForbidden}},
		{Tool: "files.delete", Level: ports.LevelConfirm, Default: ports.LevelConfirm, Allowed: policy.AllowedLevels(ports.LevelConfirm)},
		{Tool: "notes.delete", Level: ports.LevelForbidden, Default: ports.LevelAuto, Allowed: policy.AllowedLevels(ports.LevelAuto)},
		{Tool: "notes.read", Level: ports.LevelAuto, Default: ports.LevelAuto, Allowed: policy.AllowedLevels(ports.LevelAuto)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	for _, l := range got {
		if l.Differs() != (l.Tool == "notes.delete") {
			t.Errorf("%s: differs %v", l.Tool, l.Differs())
		}
	}
}

// A conversation created before E26 has no copy: it follows the ceiling,
// even for a tool only a user's wildcard makes automatic.
func TestToolLevelsWithoutSettingsFollowTheCeiling(t *testing.T) {
	user := ceiling(t, "notes.*", "auto")
	got, err := user.ToolLevels(nil, false, []string{"notes.read"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Level != ports.LevelAuto || got[0].Differs() {
		t.Errorf("got %+v", got[0])
	}
}

func TestToolLevelsRefuseInvalidRules(t *testing.T) {
	if _, err := ceiling(t).ToolLevels(rules("bad pattern", "auto"), true, nil); err == nil {
		t.Error("an invalid rule was accepted")
	}
}

func TestWithRuleReplacesOrAddsTheExactRule(t *testing.T) {
	base := rules("notes.*", "auto", "notes.read", "confirm")
	got := policy.WithRule(base, ports.PermissionRule{Pattern: "notes.read", Level: ports.LevelForbidden})
	if want := rules("notes.*", "auto", "notes.read", "forbidden"); !reflect.DeepEqual(got, want) {
		t.Errorf("replace: %v", got)
	}
	if base[1].Level != ports.LevelConfirm {
		t.Error("the rules given were changed")
	}
	got = policy.WithRule(base, ports.PermissionRule{Pattern: "notes.delete", Level: ports.LevelForbidden})
	if want := rules("notes.*", "auto", "notes.read", "confirm", "notes.delete", "forbidden"); !reflect.DeepEqual(got, want) {
		t.Errorf("add: %v", got)
	}
	within := &ports.Constraints{Folders: []string{"/home/me/Projects"}, Outside: ports.LevelConfirm}
	got = policy.WithRule(base, ports.PermissionRule{Pattern: "notes.read", Level: ports.LevelAuto, Constraints: within})
	if !reflect.DeepEqual(got[1].Constraints, within) || got[1].Constraints == within || got[1].Level != ports.LevelAuto {
		t.Errorf("constrained: %+v", got[1])
	}
	got = policy.WithRule(base, ports.PermissionRule{Pattern: "notes.read", Level: ports.LevelForbidden, Constraints: within})
	if got[1].Constraints != nil {
		t.Errorf("a forbidden rule kept its constraints: %+v", got[1])
	}
}

func TestStricterOrdersTheLevels(t *testing.T) {
	if !policy.Stricter(ports.LevelForbidden, ports.LevelConfirm) || !policy.Stricter(ports.LevelConfirm, ports.LevelAuto) {
		t.Error("forbidden > confirm > auto")
	}
	if policy.Stricter(ports.LevelAuto, ports.LevelAuto) || policy.Stricter(ports.LevelAuto, ports.LevelConfirm) {
		t.Error("a level is not stricter than itself nor than a stricter one")
	}
}
