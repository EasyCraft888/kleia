package command_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
)

func TestZeroCommandRefusesToRun(t *testing.T) {
	for name, cmd := range map[string]*command.Command{"valeur zéro": {}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			res, err := cmd.Execute(context.Background(), command.Invocation{}, nil)
			if !errors.Is(err, command.ErrInvalidCommand) {
				t.Fatalf("erreur = %v, attendu ErrInvalidCommand", err)
			}
			if res.Status != command.StatusFailed {
				t.Errorf("statut = %s", res.Status)
			}
			if cmd.Valid() {
				t.Error("une commande vide ne doit pas être valide")
			}
		})
	}
}

func TestCommandFieldsAreUnexported(t *testing.T) {
	typ := reflect.TypeFor[command.Command]()
	for i := range typ.NumField() {
		if f := typ.Field(i); f.IsExported() {
			t.Errorf("champ exporté : %s", f.Name)
		}
	}
}

func TestWrapRunsHandler(t *testing.T) {
	h := commandtest.NewHandler("test.echo")
	cmd, err := command.NewCore().Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cmd.Execute(context.Background(), command.Invocation{}, []byte(`{}`))
	if err != nil || res.Status != command.StatusSuccess || res.Output.Text != "ok" {
		t.Fatalf("résultat = %+v, %v", res, err)
	}
	if len(h.Calls()) != 1 {
		t.Errorf("handler appelé %d fois", len(h.Calls()))
	}
}

func TestWrapRejectsInvalidDeclarations(t *testing.T) {
	core := command.NewCore()
	cases := map[string]*commandtest.Handler{
		"nom sans préfixe":  commandtest.NewHandler("delete"),
		"nom en majuscules": commandtest.NewHandler("Files.Delete"),
		"impact absent":     {Name: "test.a", Trust: command.Trusted},
		"fiabilité absente": {Name: "test.a", Impact: command.ReadOnly},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := core.Wrap(h); err == nil {
				t.Error("déclaration invalide acceptée")
			}
		})
	}
	if _, err := core.Wrap(nil); err == nil {
		t.Error("handler nil accepté")
	}
	var nilCore *command.Core
	if _, err := nilCore.Wrap(commandtest.NewHandler("test.a")); err == nil {
		t.Error("cœur nil accepté")
	}
}
