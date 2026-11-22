package policy_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
)

func TestResolveContamination(t *testing.T) {
	p, err := policy.New(rules(
		"files.read", "auto",
		"files.write", "auto",
		"files.delete", "confirm",
		"email.send", "forbidden",
	))
	if err != nil {
		t.Fatal(err)
	}
	once := []ports.Scope{ports.ScopeOnce}
	both := []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	cases := []struct {
		name   string
		call   policy.Call
		level  ports.PermissionLevel
		reason ports.ApprovalReason
		scopes []ports.Scope
	}{
		{"automatique, session saine", policy.Call{Tool: "files.write", SideEffect: true}, ports.LevelAuto, "", nil},
		{"contaminée + effet de bord : auto devient confirm", policy.Call{Tool: "files.write", SideEffect: true, Contaminated: true}, ports.LevelConfirm, ports.ReasonContaminated, once},
		{"contaminée + lecture seule : reste auto", policy.Call{Tool: "files.read", Contaminated: true}, ports.LevelAuto, "", nil},
		{"confirm, session saine : deux portées", policy.Call{Tool: "files.delete", SideEffect: true}, ports.LevelConfirm, ports.ReasonPolicy, both},
		{"confirm, contaminée : une fois seulement", policy.Call{Tool: "files.delete", SideEffect: true, Contaminated: true}, ports.LevelConfirm, ports.ReasonPolicy, once},
		{"sans règle, contaminée : une fois seulement", policy.Call{Tool: "notes.read", Contaminated: true}, ports.LevelConfirm, ports.ReasonPolicy, once},
		{"interdit, contaminée : reste interdit", policy.Call{Tool: "email.send", SideEffect: true, Contaminated: true}, ports.LevelForbidden, "", nil},
		{"interdit, session saine", policy.Call{Tool: "email.send", SideEffect: true}, ports.LevelForbidden, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := p.Resolve(c.call)
			if got.Level != c.level || got.Reason != c.reason || !slices.Equal(got.Scopes, c.scopes) {
				t.Errorf("%+v, attendu %s / %q / %v", got, c.level, c.reason, c.scopes)
			}
		})
	}
}

func TestResolveOnceOnly(t *testing.T) {
	p, err := policy.New(rules("email.send", "auto", "files.delete", "forbidden"))
	if err != nil {
		t.Fatal(err)
	}
	once := []ports.Scope{ports.ScopeOnce}
	cases := []struct {
		name   string
		call   policy.Call
		level  ports.PermissionLevel
		scopes []ports.Scope
	}{
		{"default level, sound conversation", policy.Call{Tool: "email.draft", SideEffect: true, OnceOnly: true}, ports.LevelConfirm, once},
		{"auto stays auto", policy.Call{Tool: "email.send", SideEffect: true, OnceOnly: true}, ports.LevelAuto, nil},
		{"auto, contaminated", policy.Call{Tool: "email.send", SideEffect: true, Contaminated: true, OnceOnly: true}, ports.LevelConfirm, once},
		{"forbidden stays forbidden", policy.Call{Tool: "files.delete", SideEffect: true, OnceOnly: true}, ports.LevelForbidden, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := p.Resolve(c.call)
			if got.Level != c.level || !slices.Equal(got.Scopes, c.scopes) {
				t.Errorf("%+v, want %s / %v", got, c.level, c.scopes)
			}
		})
	}
}
