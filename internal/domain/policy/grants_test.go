package policy_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

func TestDedicatedFollowsTheChain(t *testing.T) {
	ceiling, err := policy.New(rules("files.*", "auto", "email.send", "confirm"))
	if err != nil {
		t.Fatal(err)
	}
	ceiling = ceiling.WithGrants([]ports.Grant{{Tool: "files.write"}, {Tool: "email.send"}})
	if scope, ok := ceiling.Dedicated("files.write", nil, nil); !ok || scope != ports.ScopeDefaults {
		t.Errorf("defaults' grant: %q %v", scope, ok)
	}
	if _, ok := ceiling.Dedicated("files.delete", nil, nil); ok {
		t.Error("no grant for files.delete")
	}
	// The conversation's own grant covers it whatever its rules.
	conv, err := ceiling.Within(rules("files.write", "confirm"))
	if err != nil {
		t.Fatal(err)
	}
	if scope, ok := conv.Dedicated("files.write", nil, []ports.Grant{{Tool: "files.write"}}); !ok || scope != ports.ScopeConversation {
		t.Errorf("conversation's grant: %q %v", scope, ok)
	}
	// Stricter than the ceiling in the conversation: the defaults' grant
	// does not cover it.
	if _, ok := conv.Dedicated("files.write", nil, nil); ok {
		t.Error("the conversation's restriction must win over the defaults' grant")
	}
	// Same level as the ceiling: covered.
	if scope, ok := conv.Dedicated("email.send", nil, nil); !ok || scope != ports.ScopeDefaults {
		t.Errorf("email.send: %q %v", scope, ok)
	}
	var none *policy.Policy
	if _, ok := none.Dedicated("files.write", nil, nil); ok {
		t.Error("a nil policy holds no grant")
	}
	if none.Grants() != nil || len(ceiling.Grants()) != 2 {
		t.Error("Grants")
	}
	if g := none.WithGrants([]ports.Grant{{Tool: "a.b"}}); len(g.Grants()) != 1 {
		t.Error("WithGrants on nil")
	}
}

func TestWithGrantReplacesTheToolsGrant(t *testing.T) {
	in := []ports.Grant{{Tool: "a.b"}, {Tool: "c.d"}}
	out := policy.WithGrant(in, ports.Grant{Tool: "a.b", Constraints: &ports.Constraints{Folders: []string{abs("x")}}})
	if len(out) != 2 || out[0].Constraints == nil || in[0].Constraints != nil {
		t.Errorf("replace: %+v (in %+v)", out, in)
	}
	if out := policy.WithGrant(in, ports.Grant{Tool: "e.f"}); len(out) != 3 || out[2].Tool != "e.f" {
		t.Errorf("append: %+v", out)
	}
}

func TestCheckGrants(t *testing.T) {
	ok := []ports.Grant{{Tool: "files.write"}, {Tool: "email.send", Constraints: &ports.Constraints{Recipients: []string{"@work.test"}}}}
	if err := policy.CheckGrants(ok); err != nil {
		t.Fatal(err)
	}
	for name, grants := range map[string][]ports.Grant{
		"pattern":   {{Tool: "files.*"}},
		"twice":     {{Tool: "files.write"}, {Tool: "files.write"}},
		"empty":     {{Tool: "files.write", Constraints: &ports.Constraints{}}},
		"relative":  {{Tool: "files.write", Constraints: &ports.Constraints{Folders: []string{"docs"}}}},
		"no prefix": {{Tool: "write"}},
	} {
		err := policy.CheckGrants(grants)
		if c, found := errcode.As(err); !found || c.Code != errcode.SettingsInvalidGrant {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSameRulesIgnoresTheGrants(t *testing.T) {
	a, err := policy.New(rules("files.*", "auto"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := policy.New(rules("files.*", "auto"))
	if err != nil {
		t.Fatal(err)
	}
	if !a.SameRules(b.WithGrants([]ports.Grant{{Tool: "files.write"}})) {
		t.Error("only the grants differ")
	}
	c, err := policy.New(rules("files.*", "confirm"))
	if err != nil {
		t.Fatal(err)
	}
	if a.SameRules(c) {
		t.Error("the levels differ")
	}
	var none *policy.Policy
	if !none.SameRules(nil) || none.SameRules(a) {
		t.Error("nil policies")
	}
}

func TestDedicatedGrantWithConstraints(t *testing.T) {
	p := (*policy.Policy)(nil).WithGrants([]ports.Grant{{Tool: "files.write", Constraints: &ports.Constraints{Folders: []string{abs("home", "me", "Projects")}}}})
	inside := &ports.Targets{Folders: []string{abs("home", "me", "Projects", "report.md")}}
	outside := &ports.Targets{Folders: []string{abs("etc", "hosts")}}
	if _, ok := p.Dedicated("files.write", inside, nil); !ok {
		t.Error("inside the folder")
	}
	if _, ok := p.Dedicated("files.write", outside, nil); ok {
		t.Error("outside the folder")
	}
	if _, ok := p.Dedicated("files.write", nil, nil); ok {
		t.Error("targets unknown: a bounded grant covers nothing")
	}
	// The grant that covers the call, a copy, as the journal records it.
	g, scope, ok := p.DedicatedGrant("files.write", inside, nil)
	if !ok || scope != ports.ScopeDefaults || g.Tool != "files.write" || g.Constraints == nil || g.Constraints.Folders[0] != abs("home", "me", "Projects") {
		t.Fatalf("grant %+v, scope %q", g, scope)
	}
	g.Constraints.Folders[0] = abs()
	if _, ok := p.Dedicated("files.write", inside, nil); !ok {
		t.Error("the grant returned shares its constraints")
	}
	own := []ports.Grant{{Tool: "files.write"}}
	if g, scope, ok := p.DedicatedGrant("files.write", nil, own); !ok || scope != ports.ScopeConversation || g.Constraints != nil {
		t.Fatalf("conversation grant %+v, scope %q", g, scope)
	}
}

func TestGrantBounds(t *testing.T) {
	ceiling, err := policy.New([]ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelAuto, Constraints: &ports.Constraints{Folders: []string{abs("home", "me")}, Outside: ports.LevelConfirm}},
		{Pattern: "email.send", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Recipients: []string{"@work.test", "bob@friends.net"}, Outside: ports.LevelConfirm}},
		{Pattern: "notes.create", Level: ports.LevelConfirm},
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := ceiling.GrantBounds("notes.create"); !ok || b != nil {
		t.Errorf("unbounded: %+v %v", b, ok)
	}
	if b, ok := ceiling.GrantBounds("files.write"); !ok || b == nil || b.Folders[0] != abs("home", "me") || b.Outside != "" {
		t.Errorf("ceiling's: %+v %v", b, ok)
	}
	conv, err := ceiling.Within([]ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Folders: []string{abs("home", "me", "Projects"), abs("tmp")}, Outside: ports.LevelConfirm}},
		{Pattern: "email.send", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Recipients: []string{"alice@work.test", "@other.test"}, Outside: ports.LevelConfirm}},
		{Pattern: "notes.create", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Accounts: []string{"work"}, Outside: ports.LevelConfirm}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := conv.GrantBounds("files.write"); !ok || len(b.Folders) != 1 || b.Folders[0] != abs("home", "me", "Projects") {
		t.Errorf("both sides: %+v %v", b, ok)
	}
	if b, ok := conv.GrantBounds("email.send"); !ok || len(b.Recipients) != 1 || b.Recipients[0] != "alice@work.test" {
		t.Errorf("recipients: %+v %v", b, ok)
	}
	if b, ok := conv.GrantBounds("notes.create"); !ok || b.Accounts[0] != "work" {
		t.Errorf("conversation's only: %+v %v", b, ok)
	}
	none, err := ceiling.Within([]ports.PermissionRule{
		{Pattern: "files.*", Level: ports.LevelConfirm, Constraints: &ports.Constraints{Folders: []string{abs("srv")}, Outside: ports.LevelConfirm}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := none.GrantBounds("files.write"); ok {
		t.Error("nothing in common")
	}
	var nilPolicy *policy.Policy
	if b, ok := nilPolicy.GrantBounds("a.b"); !ok || b != nil {
		t.Error("nil policy")
	}
}
