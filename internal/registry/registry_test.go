package registry_test

import (
	"context"
	"encoding/json"
	"slices"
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
		t.Error("nom en double accepté")
	}
	// Doublon dans un même lot : rien n'est enregistré.
	b := env.Wrap(t, commandtest.NewHandler("notes.write"))
	if err := r.Register(b, env.Wrap(t, commandtest.NewHandler("notes.write"))); err == nil {
		t.Error("doublon dans un lot accepté")
	}
	if got := r.Names(); !slices.Equal(got, []string{"notes.read"}) {
		t.Errorf("outils = %v", got)
	}
}

func TestRegisterRefusesInvalidCommands(t *testing.T) {
	r := registry.New()
	for name, cmd := range map[string]*command.Command{"nil": nil, "valeur zéro": {}} {
		if err := r.Register(cmd); err == nil {
			t.Errorf("%s : commande invalide acceptée", name)
		}
	}
	if len(r.Names()) != 0 {
		t.Error("le registre doit rester vide")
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
	if got, want := names(r.Tools()), []string{"files.read", "notes.read"}; !slices.Equal(got, want) {
		t.Errorf("outils proposés = %v, attendu %v", got, want)
	}

	// La liste suit la politique en vigueur.
	p, err := policy.New(commandtest.Rules("notes.*", "forbidden"))
	if err != nil {
		t.Fatal(err)
	}
	env.Core.SetPolicy(p)
	if got, want := names(r.Tools()), []string{"email.read", "email.send", "files.delete", "files.read"}; !slices.Equal(got, want) {
		t.Errorf("après changement de politique : %v, attendu %v", got, want)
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
	tools := r.Tools()
	if len(tools) != 1 || tools[0].Description == "" || string(tools[0].InputSchema) != h.Schema {
		t.Errorf("outils = %+v", tools)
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
		t.Fatalf("résultat = %+v, %v", res, err)
	}
	if len(env.Journal.Entries()) != 1 {
		t.Error("l'appel n'est pas passé par la Command (pas de journal)")
	}

	res, err = r.Execute(context.Background(), command.Invocation{}, ports.ToolCall{Name: "notes.unknown"})
	if err != nil || res.Status != command.StatusUnknownTool {
		t.Errorf("outil inconnu : %+v, %v", res, err)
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
		t.Errorf("%d outils retirés", n)
	}
	if got := r.Names(); !slices.Equal(got, []string{"dockerfile.lint"}) {
		t.Errorf("outils restants = %v", got)
	}
}
