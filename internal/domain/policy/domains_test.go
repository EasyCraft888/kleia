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

func TestAUserApprovedCallIsNeverAskedAgainButStillRefused(t *testing.T) {
	builtin := []ports.PermissionRule{{Pattern: "artifact.fetch", Level: ports.LevelAuto}}
	outside := &ports.Targets{Domains: []string{"other.org"}}
	inside := &ports.Targets{Domains: []string{"api.example.com"}}
	// Every rule that confirms, inside or outside its constraints, from
	// the tool's own rule or a catch-all: the user's approval answers it.
	confirming := map[string][]ports.PermissionRule{
		"outside a rule's domains": {constrained("artifact.fetch", ports.LevelAuto, domains("example.com"))},
		"a rule at confirm":        {{Pattern: "artifact.fetch", Level: ports.LevelConfirm}},
		"inside a rule at confirm": {constrained("artifact.fetch", ports.LevelConfirm, domains("example.com"))},
		"a catch-all at confirm":   {{Pattern: "*", Level: ports.LevelConfirm}},
	}
	for name, user := range confirming {
		rules, err := policy.WithDefaults(user, builtin...)
		if err != nil {
			t.Fatal(err)
		}
		for _, targets := range []*ports.Targets{outside, inside, nil} {
			call := policy.Call{Tool: "artifact.fetch", SideEffect: true, Targets: targets}
			if resolution := rules.Resolve(call); resolution.Level == ports.LevelConfirm {
				call.UserApproved = true
				if approved := rules.Resolve(call); approved.Level != ports.LevelAuto || approved.Reason != "" {
					t.Errorf("%s, %+v, approved by the user: %+v", name, targets, approved)
				}
			}
		}
		if resolution := rules.Resolve(policy.Call{Tool: "artifact.fetch", Targets: outside}); resolution.Level != ports.LevelConfirm {
			t.Errorf("%s, not approved: %+v", name, resolution)
		}
	}
	// A rule that forbids, or forbids outside its domains, still refuses.
	forbidding := map[string][]ports.PermissionRule{
		"forbidden":         {{Pattern: "artifact.fetch", Level: ports.LevelForbidden}},
		"forbidden outside": {constrained("artifact.fetch", ports.LevelAuto, ports.Constraints{Domains: []string{"example.com"}, Outside: ports.LevelForbidden})},
		"catch-all":         {{Pattern: "*", Level: ports.LevelForbidden}},
	}
	for name, user := range forbidding {
		rules, err := policy.WithDefaults(user, builtin...)
		if err != nil {
			t.Fatal(err)
		}
		if resolution := rules.Resolve(policy.Call{Tool: "artifact.fetch", Targets: outside, UserApproved: true}); resolution.Level != ports.LevelForbidden {
			t.Errorf("%s: %+v", name, resolution)
		}
	}
	// A contaminated call with a side effect still asks: the viewer never
	// marks one so.
	rules, err := policy.WithDefaults(nil, builtin...)
	if err != nil {
		t.Fatal(err)
	}
	if resolution := rules.Resolve(policy.Call{Tool: "artifact.fetch", SideEffect: true, Contaminated: true, UserApproved: true}); resolution.Level != ports.LevelConfirm {
		t.Errorf("contaminated: %+v", resolution)
	}
}

func TestInternationalisedHostsAreComparedInPunycode(t *testing.T) {
	cases := map[string]string{
		"evil.公司.cn":            "evil.xn--55qx5d.cn",
		"evil.xn--55qx5d.cn":    "evil.xn--55qx5d.cn",
		"data.\u0435xample.com": "xn--xample-2of.com", // a Cyrillic "е"
		"ｅｘａｍｐｌｅ.com":           "example.com",        // fullwidth, mapped
		"Bücher.example":        "xn--bcher-kva.example",
	}
	for host, want := range cases {
		if got, err := policy.RegistrableDomain(host); err != nil || got != want {
			t.Errorf("RegistrableDomain(%q) = %q, %v; want %q", host, got, err, want)
		}
	}
	// 公司.cn is a public suffix: never a domain, by either spelling.
	for _, suffix := range []string{"公司.cn", "xn--55qx5d.cn"} {
		if got, err := policy.RegistrableDomain(suffix); err == nil {
			t.Errorf("RegistrableDomain(%q) = %q", suffix, got)
		}
	}
	for _, invalid := range []string{"xn--zz.com", "a\u200db.com", "b\u00fccher\u200d.example"} {
		if got, err := policy.ASCIIHost(invalid); err == nil {
			t.Errorf("ASCIIHost(%q) = %q, want a refusal", invalid, got)
		}
	}
	// A rule holds punycode: the Unicode spelling of a domain is saved so,
	// and a Unicode host matches it, never a lookalike.
	normalized := policy.NormalizeConstraints([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("Bücher.example"))}, "")
	if got := normalized[0].Constraints.Domains; len(got) != 1 || got[0] != "xn--bcher-kva.example" {
		t.Errorf("normalized %q", got)
	}
	if _, err := policy.New([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("公司.cn"))}); err == nil {
		t.Error("a Unicode public suffix was accepted")
	}
	if _, err := policy.New([]ports.PermissionRule{constrained("artifact.fetch", ports.LevelAuto, domains("bücher.example"))}); err == nil {
		t.Error("a domain not in punycode was accepted")
	}
	rules, err := policy.New(normalized)
	if err != nil {
		t.Fatal(err)
	}
	cases = map[string]string{"api.bücher.example": "auto", "api.xn--bcher-kva.example": "auto", "bucher.example": "confirm", "xn--zz.bücher.example": "confirm"}
	for host, want := range cases {
		if match := rules.LevelOf("artifact.fetch", &ports.Targets{Domains: []string{host}}); string(match.Level) != want {
			t.Errorf("%s: %+v, want %s", host, match, want)
		}
	}
}

// A call the user's approval beforehand answered says so: it is journaled
// as approved (ADR 0092). An automatic call, a forbidden one and a
// contaminated one that still asks do not.
func TestAResolutionSaysWhenTheUserApprovalAnsweredIt(t *testing.T) {
	for level, want := range map[ports.PermissionLevel]bool{
		ports.LevelConfirm:   true,
		ports.LevelAuto:      false,
		ports.LevelForbidden: false,
	} {
		rules, err := policy.New([]ports.PermissionRule{{Pattern: "files.create", Level: level}})
		if err != nil {
			t.Fatal(err)
		}
		if resolution := rules.Resolve(policy.Call{Tool: "files.create", SideEffect: true, UserApproved: true}); resolution.UserApproved != want {
			t.Errorf("%s: %+v, want UserApproved %v", level, resolution, want)
		}
		if resolution := rules.Resolve(policy.Call{Tool: "files.create", SideEffect: true}); resolution.UserApproved {
			t.Errorf("%s, not approved: %+v", level, resolution)
		}
	}
	rules, err := policy.New([]ports.PermissionRule{{Pattern: "files.create", Level: ports.LevelConfirm}})
	if err != nil {
		t.Fatal(err)
	}
	contaminated := rules.Resolve(policy.Call{Tool: "files.create", SideEffect: true, Contaminated: true, UserApproved: true})
	if contaminated.Level != ports.LevelConfirm || contaminated.UserApproved {
		t.Errorf("contaminated: %+v", contaminated)
	}
}
