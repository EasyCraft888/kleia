package policy_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// abs is an absolute path of the platform, from slash-separated elements.
func abs(elems ...string) string {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root}, elems...)...)
}

func constrained(pattern string, level ports.PermissionLevel, c ports.Constraints) ports.PermissionRule {
	return ports.PermissionRule{Pattern: pattern, Level: level, Constraints: &c}
}

func folders(paths ...string) *ports.Targets { return &ports.Targets{Folders: paths} }

func TestConstraintsValidation(t *testing.T) {
	cases := []struct {
		name string
		rule ports.PermissionRule
		kind string
	}{
		{"on a forbidden rule", constrained("files.*", ports.LevelForbidden, ports.Constraints{Folders: []string{abs("a")}}), policy.KindLevel},
		{"outside auto", constrained("files.*", ports.LevelAuto, ports.Constraints{Folders: []string{abs("a")}, Outside: ports.LevelAuto}), policy.KindOutside},
		{"empty", constrained("files.*", ports.LevelAuto, ports.Constraints{}), policy.KindEmpty},
		{"relative folder", constrained("files.*", ports.LevelAuto, ports.Constraints{Folders: []string{"Projects"}}), policy.KindFolders},
		{"home folder not expanded", constrained("files.*", ports.LevelAuto, ports.Constraints{Folders: []string{"~/Projects"}}), policy.KindFolders},
		{"empty account", constrained("email.*", ports.LevelAuto, ports.Constraints{Accounts: []string{""}}), policy.KindAccounts},
		{"recipient without @", constrained("email.send", ports.LevelAuto, ports.Constraints{Recipients: []string{"bob"}}), policy.KindRecipients},
		{"recipient with two @", constrained("email.send", ports.LevelAuto, ports.Constraints{Recipients: []string{"a@b@c"}}), policy.KindRecipients},
		{"recipient without domain", constrained("email.send", ports.LevelAuto, ports.Constraints{Recipients: []string{"bob@"}}), policy.KindRecipients},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := policy.New([]ports.PermissionRule{c.rule})
			coded, ok := errcode.As(err)
			if !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["pattern"] != c.rule.Pattern || coded.Params["kind"] != c.kind {
				t.Fatalf("err = %v, want %s {%s, %s}", err, errcode.SettingsInvalidConstraint, c.rule.Pattern, c.kind)
			}
		})
	}
	ok := []ports.PermissionRule{
		constrained("files.*", ports.LevelAuto, ports.Constraints{Folders: []string{abs("a")}}),
		constrained("email.send", ports.LevelConfirm, ports.Constraints{Recipients: []string{"@x.org", "bob@y.org"}, Accounts: []string{"work"}, Outside: ports.LevelForbidden}),
	}
	if _, err := policy.New(ok); err != nil {
		t.Fatalf("valid constraints refused: %v", err)
	}
}

func TestResolveFolders(t *testing.T) {
	projects := abs("home", "u", "Projects")
	p, err := policy.New([]ports.PermissionRule{
		constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{projects}}),
		constrained("files.delete", ports.LevelConfirm, ports.Constraints{Folders: []string{projects}, Outside: ports.LevelForbidden}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		call    policy.Call
		level   ports.PermissionLevel
		reason  ports.ApprovalReason
		outside bool
	}{
		{"inside runs", policy.Call{Tool: "files.create", Targets: folders(filepath.Join(projects, "a.txt"))}, ports.LevelAuto, "", false},
		{"the root itself", policy.Call{Tool: "files.create", Targets: folders(projects)}, ports.LevelAuto, "", false},
		{"a sibling with the same prefix is outside", policy.Call{Tool: "files.create", Targets: folders(projects + "-old")}, ports.LevelConfirm, ports.ReasonConstraint, true},
		{"one path outside is enough", policy.Call{Tool: "files.create", Targets: folders(filepath.Join(projects, "a"), abs("etc", "b"))}, ports.LevelConfirm, ports.ReasonConstraint, true},
		{"a relative path is never inside", policy.Call{Tool: "files.create", Targets: folders("a.txt")}, ports.LevelConfirm, ports.ReasonConstraint, true},
		{"no targets known: the rule's level", policy.Call{Tool: "files.create"}, ports.LevelAuto, "", false},
		{"no folder declared: the rule's level", policy.Call{Tool: "files.create", Targets: &ports.Targets{Accounts: []string{"x"}}}, ports.LevelAuto, "", false},
		{"declared, nothing touched: inside", policy.Call{Tool: "files.create", Targets: folders()}, ports.LevelAuto, "", false},
		{"outside forbidden", policy.Call{Tool: "files.delete", Targets: folders(abs("tmp", "x"))}, ports.LevelForbidden, ports.ReasonConstraint, true},
		{"inside a confirm rule asks for the policy", policy.Call{Tool: "files.delete", Targets: folders(filepath.Join(projects, "x"))}, ports.LevelConfirm, ports.ReasonPolicy, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := p.Resolve(c.call)
			if got.Level != c.level || got.Reason != c.reason {
				t.Errorf("Resolve = %s/%q, want %s/%q", got.Level, got.Reason, c.level, c.reason)
			}
			if m := p.LevelOf(c.call.Tool, c.call.Targets); m.Outside != c.outside {
				t.Errorf("Outside = %v, want %v", m.Outside, c.outside)
			}
		})
	}
	// The listing ignores the constraints: a rule whose outside is forbidden
	// is still offered.
	if p.Forbidden("files.delete") {
		t.Error("a constrained rule is forbidden for the listing")
	}
}

func TestResolveFoldersCase(t *testing.T) {
	projects := abs("home", "u", "Projects")
	p, err := policy.New([]ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{projects}})})
	if err != nil {
		t.Fatal(err)
	}
	got := p.Resolve(policy.Call{Tool: "files.create", Targets: folders(abs("home", "u", "projects", "a"))}).Level
	want := ports.LevelConfirm // a case-sensitive file system: another folder
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		want = ports.LevelAuto
	}
	if got != want {
		t.Errorf("level %s, want %s", got, want)
	}
}

func TestResolveRecipientsAndAccounts(t *testing.T) {
	p, err := policy.New([]ports.PermissionRule{
		constrained("email.send", ports.LevelAuto, ports.Constraints{Recipients: []string{"@Example.org", "Bob@friends.net"}, Accounts: []string{"work"}}),
		constrained("email.list", ports.LevelAuto, ports.Constraints{Accounts: []string{"work"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	send := func(account string, to ...string) policy.Call {
		return policy.Call{Tool: "email.send", Targets: &ports.Targets{Accounts: []string{account}, Recipients: to}}
	}
	cases := []struct {
		name  string
		call  policy.Call
		level ports.PermissionLevel
	}{
		{"a domain, any case", send("work", "ALICE@example.ORG"), ports.LevelAuto},
		{"an exact address", send("work", "bob@Friends.net"), ports.LevelAuto},
		{"another address of the friend's domain", send("work", "eve@friends.net"), ports.LevelConfirm},
		{"a subdomain is not the domain", send("work", "a@mail.example.org"), ports.LevelConfirm},
		{"a lookalike domain", send("work", "a@notexample.org"), ports.LevelConfirm},
		{"one recipient outside is enough", send("work", "a@example.org", "x@y.z"), ports.LevelConfirm},
		{"another account", send("home", "a@example.org"), ports.LevelConfirm},
		{"recipients do not apply to a tool that does not declare them", policy.Call{Tool: "email.list", Targets: &ports.Targets{Accounts: []string{"work"}}}, ports.LevelAuto},
		{"every account listed", policy.Call{Tool: "email.list", Targets: &ports.Targets{Accounts: []string{"home", "work"}}}, ports.LevelConfirm},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := p.Resolve(c.call).Level; got != c.level {
				t.Errorf("level %s, want %s", got, c.level)
			}
		})
	}
}

func TestWithinConstraintsBothSides(t *testing.T) {
	projects, kleia := abs("p"), abs("p", "kleia")
	ceiling, err := policy.New([]ports.PermissionRule{
		constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{projects}}),
		constrained("files.delete", ports.LevelConfirm, ports.Constraints{Folders: []string{projects}, Outside: ports.LevelForbidden}),
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		conv   []ports.PermissionRule
		tool   string
		path   string
		level  ports.PermissionLevel
		reason ports.ApprovalReason
	}{
		{"a conversation narrows the folders: inside both", []ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{kleia}})}, "files.create", filepath.Join(kleia, "a"), ports.LevelAuto, ""},
		{"a conversation narrows the folders: outside its own", []ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{kleia}})}, "files.create", filepath.Join(projects, "other"), ports.LevelConfirm, ports.ReasonConstraint},
		{"a conversation widening the folders is clamped", []ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{abs()}})}, "files.create", abs("etc", "x"), ports.LevelConfirm, ports.ReasonConstraint},
		{"a conversation without constraints is clamped too", []ports.PermissionRule{{Pattern: "files.create", Level: ports.LevelAuto}}, "files.create", abs("etc", "x"), ports.LevelConfirm, ports.ReasonConstraint},
		{"the ceiling's forbidden outside wins", []ports.PermissionRule{{Pattern: "files.delete", Level: ports.LevelConfirm}}, "files.delete", abs("etc", "x"), ports.LevelForbidden, ports.ReasonConstraint},
		{"a conversation may forbid its own outside", []ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{kleia}, Outside: ports.LevelForbidden})}, "files.create", filepath.Join(projects, "x"), ports.LevelForbidden, ports.ReasonConstraint},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := ceiling.Within(c.conv)
			if err != nil {
				t.Fatal(err)
			}
			got := p.Resolve(policy.Call{Tool: c.tool, Targets: folders(c.path)})
			if got.Level != c.level || got.Reason != c.reason {
				t.Errorf("Resolve = %s/%q, want %s/%q", got.Level, got.Reason, c.level, c.reason)
			}
		})
	}
}

func TestCheckWithinInvalidConstraint(t *testing.T) {
	err := policy.CheckWithin(nil, []ports.PermissionRule{constrained("files.*", ports.LevelConfirm, ports.Constraints{Folders: []string{"rel"}})}, nil)
	if coded, ok := errcode.As(err); !ok || coded.Code != errcode.SettingsInvalidConstraint || coded.Params["kind"] != policy.KindFolders {
		t.Fatalf("err = %v", err)
	}
	err = policy.RuleError(errcode.New(errcode.SettingsInvalidConstraint, "pattern", "x", "kind", "k"), "x")
	if coded, _ := errcode.As(err); coded == nil || coded.Code != errcode.SettingsInvalidConstraint {
		t.Fatalf("RuleError dropped the code: %v", err)
	}
}

func TestNormalizeConstraints(t *testing.T) {
	home := abs("home", "u")
	in := []ports.PermissionRule{
		{Pattern: "notes.*", Level: ports.LevelAuto},
		constrained("files.*", ports.LevelAuto, ports.Constraints{Folders: []string{"~", " ~/Projects/../Work/ ", "rel"}, Accounts: []string{" work "}, Recipients: []string{" @x.org"}}),
	}
	out := policy.NormalizeConstraints(in, home)
	c := out[1].Constraints
	if c.Folders[0] != home || c.Folders[1] != filepath.Join(home, "Work") || c.Folders[2] != "rel" {
		t.Errorf("folders %q", c.Folders)
	}
	if c.Accounts[0] != "work" || c.Recipients[0] != "@x.org" || c.Outside != ports.LevelConfirm {
		t.Errorf("constraints %+v", c)
	}
	if out[0].Constraints != nil || in[1].Constraints.Folders[0] != "~" || in[1].Constraints.Outside != "" {
		t.Error("the input changed, or a rule without constraints got some")
	}
}

func TestWithLevelKeepsConstraints(t *testing.T) {
	in := []ports.PermissionRule{constrained("files.create", ports.LevelAuto, ports.Constraints{Folders: []string{abs("p")}})}
	if got := policy.WithLevel(in, "files.create", ports.LevelConfirm); got[0].Constraints == nil || got[0].Constraints == in[0].Constraints {
		t.Errorf("constraints not kept as a copy: %+v", got[0])
	}
	if got := policy.WithLevel(in, "files.create", ports.LevelForbidden); got[0].Constraints != nil {
		t.Errorf("a forbidden rule kept its constraints: %+v", got[0])
	}
	if in[0].Level != ports.LevelAuto || in[0].Constraints == nil {
		t.Error("the input changed")
	}
}

func TestCoversAndConstrained(t *testing.T) {
	within := &ports.Constraints{Folders: []string{abs("p")}}
	if !policy.Covers(nil, nil) || policy.Covers(within, nil) {
		t.Error("no constraints cover every call; constraints never cover unknown targets")
	}
	if !policy.Covers(within, &ports.Targets{Folders: []string{filepath.Join(abs("p"), "a")}}) ||
		policy.Covers(within, &ports.Targets{Folders: []string{abs("q")}}) {
		t.Error("covers the targets inside only")
	}
	p, err := policy.New([]ports.PermissionRule{
		constrained("files.create", ports.LevelAuto, *within), {Pattern: "files.*", Level: ports.LevelConfirm},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Constrained("files.create") || p.Constrained("files.read") || p.Constrained("notes.read") {
		t.Error("Constrained follows the matching rule")
	}
	conv, err := p.Within([]ports.PermissionRule{constrained("files.read", ports.LevelConfirm, *within)})
	if err != nil {
		t.Fatal(err)
	}
	if !conv.Constrained("files.read") || (*policy.Policy)(nil).Constrained("x.y") {
		t.Error("Constrained reads the conversation's side too")
	}
}
