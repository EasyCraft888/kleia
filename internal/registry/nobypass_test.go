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

// Tests de non-contournement : aucun outil ne s'exécute hors de sa Command.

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

// rules : un outil de chaque niveau, et docker.* sans règle (à confirmer).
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

// Pour chaque outil enregistré, l'exécution suit le déroulé de la Command :
// l'Approver est consulté pour un outil à confirmer, un outil interdit ne
// s'exécute pas, et chaque appel est journalisé après l'exécution.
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
				t.Errorf("%s (contaminée = %v, %s) : étapes %v, attendu %v", name, contaminated, level, steps, want)
			}
			if level == ports.LevelForbidden && res.Status != command.StatusForbidden {
				t.Errorf("%s : outil interdit exécuté (%s)", name, res.Status)
			}
		}
	}
}

// Un outil interdit n'est jamais proposé au modèle, et s'il est appelé quand
// même, il est refusé et journalisé sans être exécuté.
func TestForbiddenToolCalledAnywayIsRefused(t *testing.T) {
	r, env, handlers := setup(t)
	if slices.Contains(names(r.Tools()), "email.send") {
		t.Fatal("outil interdit proposé au modèle")
	}
	for _, contaminated := range []bool{false, true} {
		res, err := r.Execute(context.Background(), command.Invocation{Contaminated: contaminated},
			ports.ToolCall{ID: "x", Name: "email.send", Args: json.RawMessage(`{"to":"a@b.c"}`)})
		if err != nil || res.Status != command.StatusForbidden || res.Decision != ports.DecisionForbidden {
			t.Errorf("résultat = %+v, %v", res, err)
		}
	}
	if n := len(handlers["email.send"].Calls()); n != 0 {
		t.Fatalf("outil interdit exécuté %d fois", n)
	}
	if n := len(env.Approver.Requests()); n != 0 {
		t.Errorf("l'Approver ne doit pas être consulté pour un outil interdit (%d demandes)", n)
	}
	for _, e := range env.Journal.Entries() {
		if e.Tool != "email.send" || e.Decision != ports.DecisionForbidden || e.Outcome != ports.OutcomeNotRun {
			t.Errorf("entrée = %+v", e)
		}
	}
}

// Le registre n'expose jamais un Handler : aucune de ses méthodes ne renvoie un
// type qui permettrait d'appeler Run directement.
func TestRegistryNeverExposesHandlers(t *testing.T) {
	handler := reflect.TypeFor[command.Handler]()
	typ := reflect.TypeFor[*registry.Registry]()
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		for j := range m.Type.NumOut() {
			out := m.Type.Out(j)
			if out == handler || (out.Kind() == reflect.Slice && out.Elem() == handler) {
				t.Errorf("Registry.%s expose un command.Handler", m.Name)
			}
		}
	}
}

// Analyse statique : en dehors du package command, aucun code de production
// n'appelle la méthode Run d'un Handler, ni par l'interface ni par un type
// concret qui l'implémente.
func TestNoHandlerRunOutsideCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("analyse du code source")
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
			t.Errorf("%s : %v", p.PkgPath, e)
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
					t.Errorf("%s : appel direct de Handler.Run hors du package command", p.Fset.Position(sel.Pos()))
				}
				return true
			})
		}
	}
	if checked == 0 {
		t.Fatal("aucun package analysé")
	}
}

func policyCall(name string, h *commandtest.Handler, contaminated bool) policy.Call {
	return policy.Call{Tool: name, SideEffect: h.Impact == command.SideEffect, Contaminated: contaminated}
}
