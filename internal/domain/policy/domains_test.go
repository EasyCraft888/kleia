package policy_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestRegistrableDomain(t *testing.T) {
	cases := map[string]string{
		"data.example.com":   "example.com",
		"Example.COM":        "example.com",
		"a.b.example.co.uk":  "example.co.uk",
		"user.github.io":     "user.github.io",
		"api.user.github.io": "user.github.io",
		"data.example.com.":  "example.com",
		"203.0.113.10":       "203.0.113.10",
		"2001:db8::1":        "2001:db8::1",
		"[2001:db8::1]":      "2001:db8::1",
	}
	for host, want := range cases {
		if got, err := policy.RegistrableDomain(host); err != nil || got != want {
			t.Errorf("RegistrableDomain(%q) = %q, %v; want %q", host, got, err, want)
		}
	}
	if got, err := policy.RegistrableDomain("\tspaced.example.org\n"); err != nil || got != "example.org" {
		t.Errorf("a host with spaces around: %q, %v", got, err)
	}
	for _, suffix := range []string{"com", "co.uk", "github.io"} {
		_, err := policy.RegistrableDomain(suffix)
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.PermissionsDomainPublicSuffix || coded.Params["domain"] != suffix {
			t.Errorf("RegistrableDomain(%q): %v, want %s", suffix, err, errcode.PermissionsDomainPublicSuffix)
		}
	}
	for _, invalid := range []string{"", "a..b", "bad host.com", "slash/example.com"} {
		if got, err := policy.RegistrableDomain(invalid); err == nil {
			t.Errorf("RegistrableDomain(%q) = %q", invalid, got)
		}
	}
}

func domains(entries ...string) ports.Constraints {
	return ports.Constraints{Domains: entries}
}

func TestDomainConstraintsValidation(t *testing.T) {
	for _, entry := range []string{"Example.com", "bad host.com", "a..b", "https://example.com", ""} {
		_, err := policy.New([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains(entry))})
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["kind"] != policy.KindDomains {
			t.Errorf("%q: %v, want %s {kind: domains}", entry, err, errcode.SettingsInvalidConstraint)
		}
	}
	for _, suffix := range []string{"com", "co.uk", "github.io"} {
		_, err := policy.New([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("example.org", suffix))})
		if coded, ok := errcode.As(err); !ok || coded.Code != errcode.PermissionsDomainPublicSuffix || coded.Params["domain"] != suffix {
			t.Errorf("%q: %v, want %s", suffix, err, errcode.PermissionsDomainPublicSuffix)
		}
	}
	valid := constrained("artifact.fetch", ports.LevelAuto, domains("example.com", "a.github.io", "api.example.org", "203.0.113.10", "2001:db8::1"))
	if _, err := policy.New([]ports.PermissionRule{valid}); err != nil {
		t.Errorf("valid domains refused: %v", err)
	}
	normalized := policy.NormalizeConstraints([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains(" Example.COM "))}, "")
	if got := normalized[0].Constraints.Domains; len(got) != 1 || got[0] != "example.com" {
		t.Errorf("normalized %q", got)
	}
}

func TestResolveDomains(t *testing.T) {
	rules, err := policy.New([]ports.PermissionRule{
		constrained("artifact.fetch", ports.LevelAuto, domains("example.com", "a.github.io", "203.0.113.10")),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]ports.PermissionLevel{
		"example.com":          ports.LevelAuto,
		"api.example.com":      ports.LevelAuto,
		"DATA.Example.com":     ports.LevelAuto,
		"a.github.io":          ports.LevelAuto,
		"x.a.github.io":        ports.LevelAuto,
		"b.github.io":          ports.LevelConfirm,
		"notexample.com":       ports.LevelConfirm,
		"example.com.evil.org": ports.LevelConfirm,
		"203.0.113.10":         ports.LevelAuto,
		"1.203.0.113.10":       ports.LevelConfirm,
		"203.0.113.1":          ports.LevelConfirm,
	}
	for host, want := range cases {
		match := rules.LevelOf("artifact.fetch", &ports.Targets{Domains: []string{host}})
		if match.Level != want || match.Outside != (want == ports.LevelConfirm) {
			t.Errorf("%s: %+v, want %s", host, match, want)
		}
	}
	// A kind the call does not declare does not apply.
	if match := rules.LevelOf("artifact.fetch", &ports.Targets{Folders: []string{abs("a")}}); match.Level != ports.LevelAuto {
		t.Errorf("no domain declared: %+v", match)
	}
}

func TestGrantBoundsIntersectDomains(t *testing.T) {
	ceiling, err := policy.New([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("example.com", "example.org"))})
	if err != nil {
		t.Fatal(err)
	}
	within, err := ceiling.Within([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("api.example.com", "other.net"))})
	if err != nil {
		t.Fatal(err)
	}
	bounds, ok := within.GrantBounds("artifact.fetch")
	if !ok || bounds == nil || len(bounds.Domains) != 1 || bounds.Domains[0] != "api.example.com" {
		t.Errorf("bounds %+v, %v", bounds, ok)
	}
}

func TestAUserApprovedCallOutsideItsConstraintsGetsTheBuiltInLevel(t *testing.T) {
	builtin := []ports.PermissionRule{{Pattern: "artifact.fetch", Level: ports.LevelAuto}}
	rules, err := policy.WithDefaults([]ports.PermissionRule{
		constrained("artifact.fetch", ports.LevelAuto, domains("example.com")),
		constrained("files.write", ports.LevelAuto, ports.Constraints{Folders: []string{abs("a")}}),
	}, builtin...)
	if err != nil {
		t.Fatal(err)
	}
	outside := &ports.Targets{Domains: []string{"other.org"}}
	call := policy.Call{Tool: "artifact.fetch", SideEffect: true, Targets: outside}
	if resolution := rules.Resolve(call); resolution.Level != ports.LevelConfirm || resolution.Reason != ports.ReasonConstraint {
		t.Errorf("not approved: %+v", resolution)
	}
	call.UserApproved = true
	if resolution := rules.Resolve(call); resolution.Level != ports.LevelAuto || resolution.Reason != "" {
		t.Errorf("approved by the user: %+v", resolution)
	}
	// A tool with no built-in rule falls back to the default level.
	files := policy.Call{Tool: "files.write", SideEffect: true, Targets: folders(abs("b")), UserApproved: true}
	if resolution := rules.Resolve(files); resolution.Level != policy.DefaultLevel {
		t.Errorf("no built-in level: %+v", resolution)
	}
	// A forbidden outside still refuses.
	strict, err := policy.WithDefaults([]ports.PermissionRule{
		constrained("artifact.fetch", ports.LevelAuto, ports.Constraints{Domains: []string{"example.com"}, Outside: ports.LevelForbidden}),
	}, builtin...)
	if err != nil {
		t.Fatal(err)
	}
	if resolution := strict.Resolve(policy.Call{Tool: "artifact.fetch", Targets: outside, UserApproved: true}); resolution.Level != ports.LevelForbidden {
		t.Errorf("forbidden outside: %+v", resolution)
	}
	// A rule at confirm still asks.
	confirm, err := policy.WithDefaults([]ports.PermissionRule{{Pattern: "artifact.fetch", Level: ports.LevelConfirm}}, builtin...)
	if err != nil {
		t.Fatal(err)
	}
	if resolution := confirm.Resolve(policy.Call{Tool: "artifact.fetch", Targets: outside, UserApproved: true}); resolution.Level != ports.LevelConfirm {
		t.Errorf("a rule at confirm: %+v", resolution)
	}
}
