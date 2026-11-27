package policy_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func patterns(rules []ports.PermissionRule) []string {
	out := []string{}
	for _, r := range rules {
		out = append(out, r.Pattern)
	}
	return out
}

func TestClamp(t *testing.T) {
	tools := []string{"files.read", "files.write", "email.send", "email.read"}
	for _, tc := range []struct {
		name          string
		ceiling, conv []string
		kept, dropped []string
	}{
		{
			name:    "rules within the ceiling stay",
			ceiling: []string{"files.*", "confirm"},
			conv:    []string{"files.*", "confirm", "email.send", "forbidden"},
			kept:    []string{"files.*", "email.send"},
		},
		{
			name:    "a looser rule goes",
			ceiling: []string{"files.*", "confirm", "email.send", "confirm"},
			conv:    []string{"files.*", "auto", "email.send", "confirm"},
			kept:    []string{"email.send"},
			dropped: []string{"files.*"},
		},
		{
			name:    "every looser rule goes",
			ceiling: []string{"files.*", "confirm", "email.*", "forbidden"},
			conv:    []string{"files.*", "auto", "files.write", "confirm", "email.read", "auto"},
			kept:    []string{"files.write"},
			dropped: []string{"files.*", "email.read"},
		},
		{
			name:    "a built-in default is not the conversation's",
			ceiling: nil,
			conv:    nil,
			kept:    []string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kept, dropped := policy.Clamp(ceiling(t, tc.ceiling...), rules(tc.conv...), tools)
			if !slices.Equal(patterns(kept), tc.kept) || !slices.Equal(patterns(dropped), append([]string{}, tc.dropped...)) {
				t.Fatalf("kept %v, dropped %v", patterns(kept), patterns(dropped))
			}
		})
	}
}

// An invalid rule, or a second rule of one pattern, is dropped too.
func TestClampDropsInvalidRules(t *testing.T) {
	conv := []ports.PermissionRule{
		{Pattern: "files.*", Level: "loose"},
		{Pattern: "email.send", Level: ports.LevelConfirm},
		{Pattern: "email.send", Level: ports.LevelAuto},
	}
	kept, dropped := policy.Clamp(nil, conv, []string{"email.send"})
	if !slices.Equal(patterns(kept), []string{"email.send"}) || kept[0].Level != ports.LevelConfirm || len(dropped) != 2 {
		t.Fatalf("kept %+v, dropped %+v", kept, dropped)
	}
	conv[1].Level = ports.LevelForbidden
	if kept[0].Level != ports.LevelConfirm {
		t.Fatal("the kept rules share the caller's")
	}
}

// Dropping a rule can let a looser one match a tool: it goes too.
func TestClampChecksAgainAfterADrop(t *testing.T) {
	kept, dropped := policy.Clamp(ceiling(t, "files.write", "confirm"),
		rules("files.*", "auto", "files.write", "auto", "email.send", "confirm"), []string{"files.write"})
	if !slices.Equal(patterns(kept), []string{"email.send"}) || !slices.Equal(patterns(dropped), []string{"files.write", "files.*"}) {
		t.Fatalf("kept %v, dropped %v", patterns(kept), patterns(dropped))
	}
}
