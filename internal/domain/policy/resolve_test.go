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
	both := []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	always := []ports.Scope{ports.ScopeOnce, ports.ScopeConversation, ports.ScopeDefaults}
	cases := []struct {
		name   string
		call   policy.Call
		level  ports.PermissionLevel
		reason ports.ApprovalReason
		scopes []ports.Scope
	}{
		{"automatic, sound session", policy.Call{Tool: "files.write", SideEffect: true}, ports.LevelAuto, "", nil},
		{"contaminated + side effect: auto becomes confirm", policy.Call{Tool: "files.write", SideEffect: true, Contaminated: true}, ports.LevelConfirm, ports.ReasonContaminated, always},
		{"contaminated + read-only: stays auto", policy.Call{Tool: "files.read", Contaminated: true}, ports.LevelAuto, "", nil},
		{"confirm, sound session: two scopes", policy.Call{Tool: "files.delete", SideEffect: true}, ports.LevelConfirm, ports.ReasonPolicy, both},
		{"confirm, contaminated: always instead of the session", policy.Call{Tool: "files.delete", SideEffect: true, Contaminated: true}, ports.LevelConfirm, ports.ReasonPolicy, always},
		{"no rule, contaminated: always instead of the session", policy.Call{Tool: "notes.read", Contaminated: true}, ports.LevelConfirm, ports.ReasonPolicy, always},
		{"forbidden, contaminated: stays forbidden", policy.Call{Tool: "email.send", SideEffect: true, Contaminated: true}, ports.LevelForbidden, "", nil},
		{"forbidden, sound session", policy.Call{Tool: "email.send", SideEffect: true}, ports.LevelForbidden, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := p.Resolve(c.call)
			if got.Level != c.level || got.Reason != c.reason || !slices.Equal(got.Scopes, c.scopes) {
				t.Errorf("%+v, want %s / %q / %v", got, c.level, c.reason, c.scopes)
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

func TestResolveStrictSession(t *testing.T) {
	base, err := policy.New(rules("files.write", "auto", "files.delete", "confirm"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := base.WithContamination(ports.ContaminationSettings{StrictSession: true})
	if err != nil {
		t.Fatal(err)
	}
	once := []ports.Scope{ports.ScopeOnce}
	both := []ports.Scope{ports.ScopeOnce, ports.ScopeSession}
	cases := []struct {
		name   string
		call   policy.Call
		scopes []ports.Scope
	}{
		{"contaminated, escalated: once only", policy.Call{Tool: "files.write", SideEffect: true, Contaminated: true}, once},
		{"contaminated, confirm: once only", policy.Call{Tool: "files.delete", SideEffect: true, Contaminated: true}, once},
		{"sound conversation: two scopes", policy.Call{Tool: "files.delete", SideEffect: true}, both},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := p.Resolve(c.call)
			if !slices.Equal(got.Scopes, c.scopes) || got.Contaminated != c.call.Contaminated {
				t.Errorf("%+v, want %v", got, c.scopes)
			}
		})
	}
	if base.Resolve(policy.Call{Tool: "files.delete"}).Level != p.Resolve(policy.Call{Tool: "files.delete"}).Level {
		t.Error("WithContamination must keep the rules")
	}
}
