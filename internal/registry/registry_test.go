package registry_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

func names(tools []ports.ToolSpec) []string {
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

func TestRegisterRefusesDuplicates(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	a := env.Wrap(t, commandtest.NewHandler("notes.read"))
	if err := r.Register(a); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(env.Wrap(t, commandtest.NewHandler("notes.read"))); err == nil {
		t.Error("duplicate name accepted")
	}
	// Duplicate within one batch: nothing is registered.
	b := env.Wrap(t, commandtest.NewHandler("notes.write"))
	if err := r.Register(b, env.Wrap(t, commandtest.NewHandler("notes.write"))); err == nil {
		t.Error("duplicate in a batch accepted")
	}
	if got := r.Names(); !slices.Equal(got, []string{"notes.read"}) {
		t.Errorf("tools = %v", got)
	}
}

func TestRegisterRefusesInvalidCommands(t *testing.T) {
	r := registry.New()
	for name, cmd := range map[string]*command.Command{"nil": nil, "zero value": {}} {
		if err := r.Register(cmd); err == nil {
			t.Errorf("%s: invalid command accepted", name)
		}
	}
	if len(r.Names()) != 0 {
		t.Error("the registry must stay empty")
	}
}

func TestForbiddenToolsNeverListed(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "files.*", "auto", "files.delete", "forbidden", "email.*", "forbidden")
	r := registry.New()
	for _, name := range []string{"files.read", "files.delete", "email.send", "email.read", "notes.read"} {
		if err := r.Register(env.Wrap(t, commandtest.NewHandler(name))); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := names(r.Tools(context.Background(), "")), []string{"files.read", "notes.read"}; !slices.Equal(got, want) {
		t.Errorf("tools offered = %v, want %v", got, want)
	}

	// The list follows the current policy.
	p, err := policy.New(commandtest.Rules("notes.*", "forbidden"))
	if err != nil {
		t.Fatal(err)
	}
	env.Core.SetPolicy(p)
	if got, want := names(r.Tools(context.Background(), "")), []string{"email.read", "email.send", "files.delete", "files.read"}; !slices.Equal(got, want) {
		t.Errorf("after policy change: %v, want %v", got, want)
	}
}

// A tool forbidden in one conversation is not offered to its model, and
// stays offered in the others (ADR 0069). Its rules unreadable, the
// listing follows the user's rules: the call is still refused.
func TestToolsForbiddenInAConversationAreNotListedThere(t *testing.T) {
	perms := &commandtest.Permissions{}
	perms.Set("locked", commandtest.Rules("files.*", "auto", "files.delete", "forbidden")...)
	env := commandtest.NewEnv(t, command.Deps{Permissions: perms}, "files.*", "auto")
	r := registry.New()
	for _, name := range []string{"files.read", "files.delete"} {
		if err := r.Register(env.Wrap(t, commandtest.NewHandler(name))); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if got, want := names(r.Tools(ctx, "locked")), []string{"files.read"}; !slices.Equal(got, want) {
		t.Errorf("locked: %v, want %v", got, want)
	}
	if got, want := r.Offered(ctx, "locked"), []string{"files.read"}; !slices.Equal(got, want) {
		t.Errorf("offered in locked: %v, want %v", got, want)
	}
	if got, want := names(r.Tools(ctx, "other")), []string{"files.delete", "files.read"}; !slices.Equal(got, want) {
		t.Errorf("other: %v, want %v", got, want)
	}
	if n := perms.Reads(); n != 3 {
		t.Errorf("%d lookups, want one per listing", n)
	}
	perms.Err = errors.New("database is locked")
	if got, want := names(r.Tools(ctx, "locked")), []string{"files.delete", "files.read"}; !slices.Equal(got, want) {
		t.Errorf("unreadable: %v, want the user's %v", got, want)
	}
	res, err := r.Execute(ctx, command.Invocation{Conversation: "locked"}, ports.ToolCall{ID: "1", Name: "files.read", Args: json.RawMessage(`{}`)})
	if err != nil || res.Status != command.StatusForbidden {
		t.Errorf("unreadable call: %+v, %v", res, err)
	}
}

func TestToolSpecSentToModel(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	h := commandtest.NewHandler("notes.read")
	h.Schema = `{"type":"object","properties":{"id":{"type":"string"}}}`
	if err := r.Register(env.Wrap(t, h)); err != nil {
		t.Fatal(err)
	}
	tools := r.Tools(context.Background(), "")
	if len(tools) != 1 || tools[0].Description == "" || string(tools[0].InputSchema) != h.Schema {
		t.Errorf("tools = %+v", tools)
	}
}

func TestExecuteRoutesThroughCommand(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	h := commandtest.NewHandler("notes.read")
	if err := r.Register(env.Wrap(t, h)); err != nil {
		t.Fatal(err)
	}
	res, err := r.Execute(context.Background(), command.Invocation{Conversation: "c"}, ports.ToolCall{ID: "1", Name: "notes.read", Args: json.RawMessage(`{}`)})
	if err != nil || res.Status != command.StatusSuccess || len(h.Calls()) != 1 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if len(env.Journal.Entries()) != 1 {
		t.Error("the call did not go through the Command (no journal)")
	}

	res, err = r.Execute(context.Background(), command.Invocation{}, ports.ToolCall{Name: "notes.unknown"})
	if err != nil || res.Status != command.StatusUnknownTool {
		t.Errorf("unknown tool: %+v, %v", res, err)
	}
}

func TestUnregisterPrefix(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	for _, name := range []string{"docker.list", "docker.stop", "dockerfile.lint"} {
		if err := r.Register(env.Wrap(t, commandtest.NewHandler(name))); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.UnregisterPrefix("docker"); n != 2 {
		t.Errorf("%d tools removed", n)
	}
	if got := r.Names(); !slices.Equal(got, []string{"dockerfile.lint"}) {
		t.Errorf("remaining tools = %v", got)
	}
}

// describing is a tool whose description lists the tools offered now, as
// core.delegate lists the agents that can start (command.Describer).
type describing struct {
	*commandtest.Handler
	reg *registry.Registry
}

func (d describing) Describe() string {
	return fmt.Sprint(d.reg.Offered(context.Background(), ""))
}

// The description of a Describer is read at each listing, and may read the
// registry it is listed in: Offered gives the names the listing offers,
// forbidden ones left out, without reading any description.
func TestDescriberReadAtEachListing(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto", "files.delete", "forbidden")
	r := registry.New()
	if err := r.Register(env.Wrap(t, describing{Handler: commandtest.NewHandler("core.delegate"), reg: r})); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notes.read", "files.delete"} {
		if err := r.Register(env.Wrap(t, commandtest.NewHandler(name))); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.Tools(context.Background(), "")[0]; got.Name != "core.delegate" || got.Description != "[core.delegate notes.read]" {
		t.Fatalf("listed %+v", got)
	}
	if err := r.Register(env.Wrap(t, commandtest.NewHandler("files.read"))); err != nil {
		t.Fatal(err)
	}
	if got := r.Tools(context.Background(), "")[0].Description; got != "[core.delegate files.read notes.read]" {
		t.Errorf("after a registration: %q", got)
	}
}

func TestTargetKinds(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	r := registry.New()
	if err := r.Register(
		env.Wrap(t, commandtest.NewHandler("notes.read")),
		env.Wrap(t, commandtest.Targeted{Handler: commandtest.NewHandler("files.create")}),
	); err != nil {
		t.Fatal(err)
	}
	got := r.TargetKinds()
	if len(got) != 2 || len(got["notes.read"]) != 0 || got["notes.read"] == nil ||
		!slices.Equal(got["files.create"], []string{"folders", "accounts", "recipients"}) {
		t.Fatalf("kinds %v", got)
	}
	if (&command.Command{}).TargetKinds() != nil {
		t.Error("an invalid command declares no kind")
	}
}

// A call reads in the thread as its tool's object: one line of plain text,
// cut to ObjectLength characters (F1-8).
func TestDescribeReadsTheObjectOfACall(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	tools := registry.New()
	send := commandtest.NewHandler("email.send")
	send.Schema = `{"type":"object","properties":{"subject":{"type":"string"}}}`
	send.Activity = &command.Activity{Object: "subject"}
	remove := commandtest.NewHandler("files.delete")
	remove.Schema = `{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"}}}}`
	remove.Activity = &command.Activity{Object: "paths"}
	list := commandtest.NewHandler("tasks.list")
	list.Activity = &command.Activity{}
	if err := tools.Register(env.Wrap(t, send), env.Wrap(t, remove), env.Wrap(t, list),
		env.Wrap(t, commandtest.NewHandler("github.search"))); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, tool, arguments, object string
		known                         bool
	}{
		{"a string", "email.send", `{"subject":"Q3 quote"}`, "Q3 quote", true},
		{"an array of strings", "files.delete", `{"paths":["a.md","b.md"]}`, "a.md, b.md", true},
		{"a number", "email.send", `{"subject":42}`, "", true},
		{"an array of numbers", "files.delete", `{"paths":[1,2]}`, "", true},
		{"a missing argument", "email.send", `{"to":"claire@example.com"}`, "", true},
		{"no object declared", "tasks.list", `{"title":"Q3"}`, "", true},
		{"80 characters", "email.send", `{"subject":"` + strings.Repeat("é", 80) + `"}`, strings.Repeat("é", 80), true},
		{"81 characters", "email.send", `{"subject":"` + strings.Repeat("é", 81) + `"}`, strings.Repeat("é", 80) + "…", true},
		{"line breaks and tabs", "email.send", `{"subject":"Q3\nquote\t\r\n  final "}`, "Q3 quote final", true},
		{"a bidi override", "email.send", `{"subject":"invoice\u202etxt.exe"}`, "invoicetxt.exe", true},
		{"control characters", "email.send", `{"subject":"Q3\u0007\u0000 quote\u200b"}`, "Q3 quote", true},
		{"a raw bidi override", "email.send", "{\"subject\":\"invoice\u202etxt.exe\"}", "invoicetxt.exe", true},
		{"a bidi isolate", "email.send", `{"subject":"\u2066Q3\u2069 quote"}`, "Q3 quote", true},
		{"a direction mark", "email.send", `{"subject":"Q3\u200e quote"}`, "Q3 quote", true},
		{"a byte order mark and a tag", "email.send", "{\"subject\":\"\ufeffQ3 quote\U000e0041\"}", "Q3 quote", true},
		{"a zero-width joiner", "email.send", "{\"subject\":\"team \U0001F469\u200d\U0001F4BB\"}", "team \U0001F469\u200d\U0001F4BB", true},
		{"a zero-width non-joiner", "email.send", "{\"subject\":\"\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645\"}", "\u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645", true},
		{"invalid JSON", "email.send", `{"subject":`, "", true},
		{"no arguments", "email.send", ``, "", true},
		{"a tool Kleia does not know", "github.search", `{"subject":"Q3 quote"}`, "", false},
		{"a tool never declared", "nobody.knows", `{"subject":"Q3 quote"}`, "", false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			object, known := tools.Describe(test.tool, json.RawMessage(test.arguments))
			if object != test.object || known != test.known {
				t.Errorf("Describe = %q, %v, want %q, %v", object, known, test.object, test.known)
			}
		})
	}
}

// A declared tool reads as an action registered or not: a module switched
// off still describes its old calls (F1-8).
func TestDescribeOutlivesTheRegistration(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	tools := registry.New()
	send := commandtest.NewHandler("email.send")
	send.Schema = `{"type":"object","properties":{"subject":{"type":"string"}}}`
	send.Activity = &command.Activity{Object: "subject"}
	tools.Declare(env.Wrap(t, send), env.Wrap(t, commandtest.NewHandler("email.other")))
	if names := tools.Names(); len(names) != 0 {
		t.Fatalf("declared tools registered: %v", names)
	}
	if object, known := tools.Describe("email.send", json.RawMessage(`{"subject":"Q3"}`)); !known || object != "Q3" {
		t.Errorf("declared: %q, %v", object, known)
	}
	if _, known := tools.Describe("email.other", nil); known {
		t.Error("a tool without an activity reads as known")
	}
	if err := tools.Register(env.Wrap(t, send)); err != nil {
		t.Fatal(err)
	}
	tools.UnregisterPrefix("email")
	if object, known := tools.Describe("email.send", json.RawMessage(`{"subject":"Q3"}`)); !known || object != "Q3" {
		t.Errorf("unregistered: %q, %v", object, known)
	}
}

// An MCP server named like a built-in module switched off never reads as
// Kleia's own action; the module enabled again does (F1-8).
func TestAnUndeclaredLookalikeReadsAsUnknown(t *testing.T) {
	env := commandtest.NewEnv(t, command.Deps{}, "*", "auto")
	tools := registry.New()
	send := commandtest.NewHandler("email.send")
	send.Schema = `{"type":"object","properties":{"subject":{"type":"string"}}}`
	send.Activity = &command.Activity{Object: "subject"}
	builtinSend := env.Wrap(t, send)
	tools.Declare(builtinSend)
	if err := tools.Register(env.Wrap(t, commandtest.NewHandler("email.send"))); err != nil {
		t.Fatal(err)
	}
	if object, known := tools.Describe("email.send", json.RawMessage(`{"subject":"Q3"}`)); known || object != "" {
		t.Errorf("lookalike: %q, %v", object, known)
	}
	tools.UnregisterPrefix("email")
	if err := tools.Register(builtinSend); err != nil {
		t.Fatal(err)
	}
	if object, known := tools.Describe("email.send", json.RawMessage(`{"subject":"Q3"}`)); !known || object != "Q3" {
		t.Errorf("built-in again: %q, %v", object, known)
	}
}
