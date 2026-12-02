package policy_test

import (
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// builtins stand for corePolicy's defaults of the core tools.
var builtins = rules("core.ask_user", "auto", "files.read", "auto", "files.delete", "confirm")

func ceiling(t *testing.T, pairs ...string) *policy.Policy {
	t.Helper()
	p, err := policy.WithDefaults(rules(pairs...), builtins...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func within(t *testing.T, p *policy.Policy, pairs ...string) *policy.Policy {
	t.Helper()
	c, err := p.Within(rules(pairs...))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The level is the stricter of two independent longest matches; the pattern
// is the stricter side's, the conversation's on a tie.
func TestWithinKeepsTheStricterSide(t *testing.T) {
	user := ceiling(t, "notes.*", "auto", "email.send", "confirm", "web.*", "forbidden", "calendar.read", "auto")
	conv := within(t, user,
		"notes.delete", "forbidden", // tighter, exact
		"notes.*", "auto", // repeats
		"email.*", "auto", // looser wildcard than the user's exact rule
		"web.search", "auto", // looser exact than a forbidden wildcard
		"calendar.*", "confirm", // tighter wildcard than the user's exact rule
	)
	cases := []struct {
		tool    string
		level   ports.PermissionLevel
		pattern string
	}{
		{"notes.delete", ports.LevelForbidden, "notes.delete"},
		{"notes.read", ports.LevelAuto, "notes.*"},
		{"email.send", ports.LevelConfirm, "email.send"},
		{"email.read", ports.LevelConfirm, ""}, // no rule of the user's: its default level is stricter
		{"web.search", ports.LevelForbidden, "web.*"},
		{"calendar.read", ports.LevelConfirm, "calendar.*"},
		{"unknown.tool", ports.LevelConfirm, ""},
	}
	for _, c := range cases {
		got := conv.Level(c.tool)
		if got.Level != c.level || got.Pattern != c.pattern {
			t.Errorf("%s: %+v, want %s %q", c.tool, got, c.level, c.pattern)
		}
	}
	if !conv.Forbidden("notes.delete") || user.Forbidden("notes.delete") {
		t.Error("the conversation's forbidden tool leaks to the ceiling or is lost")
	}
}

func TestATieReportsTheConversationsPattern(t *testing.T) {
	user := ceiling(t, "notes.*", "confirm")
	conv := within(t, user, "notes.read", "confirm")
	if got := conv.Level("notes.read"); got.Level != ports.LevelConfirm || got.Pattern != "notes.read" {
		t.Errorf("got %+v", got)
	}
}

func TestAToolForbiddenByTheCeilingStaysForbidden(t *testing.T) {
	user := ceiling(t, "email.send", "forbidden", "files.*", "forbidden")
	conv := within(t, user, "email.send", "auto", "*", "auto", "files.read", "auto")
	for _, tool := range []string{"email.send", "files.read", "files.delete"} {
		if !conv.Forbidden(tool) {
			t.Errorf("%s allowed in the conversation: %+v", tool, conv.Level(tool))
		}
	}
}

// The built-in defaults are on both sides: a core tool automatic for the
// user stays automatic in a conversation with settings of its own.
func TestBuiltInDefaultsAreOnBothSides(t *testing.T) {
	user := ceiling(t, "notes.*", "auto")
	for name, conv := range map[string]*policy.Policy{
		"copy of the user's rules": within(t, user, "notes.*", "auto"),
		"no rules":                 within(t, user),
	} {
		for _, tool := range []string{"core.ask_user", "files.read"} {
			if got := conv.Level(tool); got.Level != ports.LevelAuto {
				t.Errorf("%s: %s is %+v, want auto", name, tool, got)
			}
		}
		if got := conv.Level("files.delete").Level; got != ports.LevelConfirm {
			t.Errorf("%s: files.delete %s", name, got)
		}
	}
	// A conversation rule still overrides a built-in on its side.
	if got := within(t, user, "core.*", "confirm").Level("core.ask_user").Level; got != ports.LevelConfirm {
		t.Errorf("core.* confirm: %s", got)
	}
	// Without the defaults, the conversation's side would ask.
	bare, err := policy.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := within(t, bare).Level("core.ask_user").Level; got != ports.LevelConfirm {
		t.Errorf("no defaults: %s", got)
	}
}

func TestANilCeilingAsksForEverythingAndCanBeTightened(t *testing.T) {
	var none *policy.Policy
	conv := within(t, none, "files.*", "auto", "email.send", "forbidden")
	if got := conv.Level("files.read").Level; got != ports.LevelConfirm {
		t.Errorf("files.read %s, want confirm", got)
	}
	if !conv.Forbidden("email.send") {
		t.Error("email.send not forbidden")
	}
	if !conv.Contaminates("files.read", ports.TaintSource("")) || !conv.SessionWhenContaminated() {
		t.Error("a nil ceiling's contamination defaults are lost")
	}
}

func TestWithinRefusesInvalidRules(t *testing.T) {
	user := ceiling(t)
	for _, bad := range [][]ports.PermissionRule{
		rules("x*y", "auto"),
		rules("files.read", "sometimes"),
		rules("files.read", "auto", "files.read", "confirm"),
	} {
		if _, err := user.Within(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// The contamination settings come from the ceiling only; the taint and the
// once-only rule apply after the stricter-of level.
func TestTaintAndOnceOnlyUnderAConversation(t *testing.T) {
	user, err := ceiling(t, "notes.*", "auto").WithContamination(ports.ContaminationSettings{
		Exceptions: []string{"web.*"}, StrictSession: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	conv := within(t, user, "notes.*", "auto", "mail.send", "confirm")
	if conv.Contaminates("web.search", "") || !conv.Contaminates("notes.read", "") || conv.SessionWhenContaminated() {
		t.Error("the conversation lost the user's contamination settings")
	}
	res := conv.Resolve(policy.Call{Tool: "notes.create", SideEffect: true, Contaminated: true})
	if res.Level != ports.LevelConfirm || res.Reason != ports.ReasonContaminated ||
		!slices.Equal(res.Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Errorf("tainted side effect: %+v", res)
	}
	loose := within(t, ceiling(t, "mail.send", "confirm"), "mail.send", "confirm")
	res = loose.Resolve(policy.Call{Tool: "mail.send", SideEffect: true, OnceOnly: true})
	if res.Level != ports.LevelConfirm || !slices.Equal(res.Scopes, []ports.Scope{ports.ScopeOnce}) {
		t.Errorf("once-only: %+v", res)
	}
	res = loose.Resolve(policy.Call{Tool: "mail.send", SideEffect: true})
	if !slices.Equal(res.Scopes, []ports.Scope{ports.ScopeOnce, ports.ScopeSession}) {
		t.Errorf("session offered: %+v", res)
	}
}

// Within does not change the receiver, and a contamination applied after
// keeps the conversation's rules.
func TestWithinIsACopy(t *testing.T) {
	user := ceiling(t, "notes.*", "auto")
	conv := within(t, user, "notes.*", "forbidden")
	if user.Forbidden("notes.read") || !conv.Forbidden("notes.read") {
		t.Fatal("Within changed its receiver")
	}
	strict, err := conv.WithContamination(ports.ContaminationSettings{StrictSession: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strict.Forbidden("notes.read") {
		t.Error("WithContamination dropped the conversation's rules")
	}
}

func TestCheckWithin(t *testing.T) {
	user := ceiling(t, "notes.*", "auto", "email.send", "forbidden", "files.delete", "forbidden")
	tools := []string{"core.ask_user", "email.read", "email.send", "files.delete", "files.read", "notes.create", "notes.read"}
	cases := []struct {
		name    string
		conv    []ports.PermissionRule
		code    errcode.Code
		pattern string
		tool    string
	}{
		{name: "copy of the user's rules", conv: rules("notes.*", "auto", "email.send", "forbidden", "files.delete", "forbidden")},
		{name: "tighter", conv: rules("notes.*", "confirm", "*", "forbidden")},
		{name: "empty", conv: nil},
		{name: "built-in left out, clamped at runtime", conv: rules("notes.*", "auto")},
		{name: "looser exact", conv: rules("email.send", "confirm"), code: errcode.SettingsAboveCeiling, pattern: "email.send", tool: "email.send"},
		{name: "looser wildcard", conv: rules("files.*", "auto"), code: errcode.SettingsAboveCeiling, pattern: "files.*", tool: "files.delete"},
		{name: "looser than the default level", conv: rules("email.*", "auto"), code: errcode.SettingsAboveCeiling, pattern: "email.*", tool: "email.read"},
		{name: "universal wildcard", conv: rules("*", "auto"), code: errcode.SettingsAboveCeiling, pattern: "*", tool: "email.read"},
		{name: "invalid pattern", conv: rules("x*y", "auto"), code: errcode.SettingsInvalidPattern, pattern: "x*y"},
		{name: "invalid level", conv: rules("notes.read", "often"), code: errcode.SettingsInvalidPattern, pattern: "notes.read"},
		{name: "duplicate", conv: rules("notes.read", "auto", "notes.read", "confirm"), code: errcode.SettingsInvalidPattern},
	}
	for _, c := range cases {
		err := policy.CheckWithin(user, c.conv, tools)
		if c.code == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		coded, ok := errcode.As(err)
		if !ok || coded.Code != c.code || coded.Params["pattern"] != c.pattern || coded.Params["tool"] != c.tool {
			t.Errorf("%s: %v, want %s pattern=%q tool=%q", c.name, err, c.code, c.pattern, c.tool)
		}
	}
	// A tool not registered yet is not checked: Within clamps it.
	if err := policy.CheckWithin(user, rules("unregistered.*", "auto"), tools); err != nil {
		t.Errorf("unregistered tool: %v", err)
	}
	// A nil ceiling asks for every tool: only confirm or forbidden fit.
	if err := policy.CheckWithin(nil, rules("notes.*", "auto"), tools); err == nil {
		t.Error("auto accepted under a nil ceiling")
	}
	if err := policy.CheckWithin(nil, rules("notes.*", "confirm"), tools); err != nil {
		t.Errorf("confirm under a nil ceiling: %v", err)
	}
}
