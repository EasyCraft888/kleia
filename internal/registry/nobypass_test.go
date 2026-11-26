package registry_test

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/types"
	"reflect"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Non-bypass tests: no tool runs outside its Command.

type tool struct {
	name   string
	impact command.Impact
}

var tools = []tool{
	{"files.read", command.ReadOnly},
	{"files.write", command.SideEffect},
	{"files.delete", command.SideEffect},
	{"email.send", command.SideEffect},
	{"email.read", command.ReadOnly},
	{"notes.read", command.ReadOnly},
	{"docker.list_containers", command.ReadOnly},
}

// rules: one tool of each level, and docker.* with no rule (to confirm).
var rules = []string{
	"files.*", "auto",
	"files.delete", "confirm",
	"email.send", "forbidden",
	"email.read", "auto",
	"notes.read", "confirm",
}

func setup(t *testing.T) (*registry.Registry, *commandtest.Env, map[string]*commandtest.Handler) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, rules...)
	r := registry.New()
	handlers := make(map[string]*commandtest.Handler)
	for _, tl := range tools {
		h := commandtest.NewHandler(tl.name)
		h.Impact = tl.impact
		name := tl.name
		h.OnRun = func() { env.Log.Add("run:" + name) }
		handlers[tl.name] = h
		if err := r.Register(env.Wrap(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	return r, env, handlers
}

// For each registered tool, execution follows the Command's flow: the
// Approver is consulted for a tool to confirm, a forbidden tool does not run,
// and each call is journaled after execution.
func TestEveryRegisteredToolRunsThroughCommand(t *testing.T) {
	for _, contaminated := range []bool{false, true} {
		r, env, handlers := setup(t)
		for _, name := range r.Names() {
			before := len(env.Log.Steps())
			inv := command.Invocation{Conversation: "c", Contaminated: contaminated}
			res, err := r.Execute(context.Background(), inv, ports.ToolCall{Name: name, Args: json.RawMessage(`{}`)})
			if err != nil {
				t.Fatalf("%s : %v", name, err)
			}
			steps := env.Log.Steps()[before:]
			level := env.Core.Policy().Resolve(policyCall(name, handlers[name], contaminated)).Level

			var want []string
			switch level {
			case ports.LevelForbidden:
				want = []string{"journal"}
			case ports.LevelConfirm:
				want = []string{"approve", "run:" + name, "journal"}
			case ports.LevelAuto:
				want = []string{"run:" + name, "journal"}
			}
			if !slices.Equal(steps, want) {
				t.Errorf("%s (contaminated = %v, %s): steps %v, want %v", name, contaminated, level, steps, want)
			}
			if level == ports.LevelForbidden && res.Status != command.StatusForbidden {
				t.Errorf("%s: forbidden tool executed (%s)", name, res.Status)
			}
		}
	}
}

// A forbidden tool is never offered to the model, and if it is called anyway,
// it is refused and journaled without being executed.
func TestForbiddenToolCalledAnywayIsRefused(t *testing.T) {
	r, env, handlers := setup(t)
	if slices.Contains(names(r.Tools(context.Background(), "")), "email.send") {
		t.Fatal("forbidden tool offered to the model")
	}
	for _, contaminated := range []bool{false, true} {
		res, err := r.Execute(context.Background(), command.Invocation{Contaminated: contaminated},
			ports.ToolCall{ID: "x", Name: "email.send", Args: json.RawMessage(`{"to":"a@b.c"}`)})
		if err != nil || res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden {
			t.Errorf("result = %+v, %v", res, err)
		}
	}
	if n := len(handlers["email.send"].Calls()); n != 0 {
		t.Fatalf("forbidden tool executed %d times", n)
	}
	if n := len(env.Approver.Requests()); n != 0 {
		t.Errorf("the Approver must not be consulted for a forbidden tool (%d requests)", n)
	}
	for _, e := range env.Journal.Entries() {
		if e.Tool != "email.send" || e.Decision != ports.DecisionForbidden || e.Outcome != ports.OutcomeNotRun {
			t.Errorf("entry = %+v", e)
		}
	}
}

// The registry never exposes a Handler: none of its methods returns a
// type that would allow calling Run directly.
func TestRegistryNeverExposesHandlers(t *testing.T) {
	handler := reflect.TypeFor[command.Handler]()
	typ := reflect.TypeFor[*registry.Registry]()
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		for j := range m.Type.NumOut() {
			out := m.Type.Out(j)
			if out == handler || (out.Kind() == reflect.Slice && out.Elem() == handler) {
				t.Errorf("Registry.%s exposes a command.Handler", m.Name)
			}
		}
	}
}

// Static analysis: outside the command package, no production code
// calls the Run method of a Handler, neither through the interface nor through a
// concrete type that implements it.
func TestNoHandlerRunOutsideCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("source code analysis")
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedSyntax | packages.NeedImports | packages.NeedDeps,
		Dir:  "../..",
	}
	pkgs, err := packages.Load(cfg, "./cmd/...", "./internal/...", "./pkg/...")
	if err != nil {
		t.Fatal(err)
	}
	const commandPath = "github.com/easycraft/kleia/internal/command"
	var iface *types.Interface
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if p.PkgPath == commandPath && p.Types != nil {
			if obj, ok := p.Types.Scope().Lookup("Handler").(*types.TypeName); ok {
				iface, _ = obj.Type().Underlying().(*types.Interface)
			}
		}
	})
	if iface == nil {
		t.Fatal("interface command.Handler introuvable")
	}

	checked := 0
	for _, p := range pkgs {
		for _, e := range p.Errors {
			t.Errorf("%s: %v", p.PkgPath, e)
		}
		if p.PkgPath == commandPath || p.TypesInfo == nil {
			continue
		}
		checked++
		for _, file := range p.Syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Run" {
					return true
				}
				selection, ok := p.TypesInfo.Selections[sel]
				if !ok || selection.Kind() != types.MethodVal {
					return true
				}
				recv := selection.Recv()
				if types.Implements(recv, iface) || types.Implements(types.NewPointer(recv), iface) {
					t.Errorf("%s: direct call to Handler.Run outside the command package", p.Fset.Position(sel.Pos()))
				}
				return true
			})
		}
	}
	if checked == 0 {
		t.Fatal("no package analysed")
	}
}

func policyCall(name string, h *commandtest.Handler, contaminated bool) policy.Call {
	return policy.Call{Tool: name, SideEffect: h.Impact == command.SideEffect, Contaminated: contaminated}
}
