package command_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/ports"
)

func TestZeroCommandRefusesToRun(t *testing.T) {
	for name, cmd := range map[string]*command.Command{"zero value": {}, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			res, err := cmd.Execute(context.Background(), command.Invocation{}, nil)
			if !errors.Is(err, command.ErrInvalidCommand) {
				t.Fatalf("error = %v, want ErrInvalidCommand", err)
			}
			if res.Status != command.StatusFailed {
				t.Errorf("statut = %s", res.Status)
			}
			if cmd.Valid() {
				t.Error("an empty command must not be valid")
			}
		})
	}
}

func TestCommandFieldsAreUnexported(t *testing.T) {
	typ := reflect.TypeFor[command.Command]()
	for i := range typ.NumField() {
		if f := typ.Field(i); f.IsExported() {
			t.Errorf("exported field: %s", f.Name)
		}
	}
}

func TestWrapRunsHandler(t *testing.T) {
	h := commandtest.NewHandler("test.echo")
	cmd, err := newCore(t).Wrap(h)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cmd.Execute(context.Background(), command.Invocation{}, []byte(`{}`))
	if err != nil || res.Status != command.StatusSuccess || res.Output.Text != "ok" {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if len(h.Calls()) != 1 {
		t.Errorf("handler called %d times", len(h.Calls()))
	}
}

func TestWrapRejectsInvalidDeclarations(t *testing.T) {
	core := newCore(t)
	cases := map[string]*commandtest.Handler{
		"name without prefix": commandtest.NewHandler("delete"),
		"uppercase name":      commandtest.NewHandler("Files.Delete"),
		"impact absent":       {Name: "test.a", Trust: command.Trusted},
		"trust missing":       {Name: "test.a", Impact: command.ReadOnly},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := core.Wrap(h); err == nil {
				t.Error("invalid declaration accepted")
			}
		})
	}
	if _, err := core.Wrap(nil); err == nil {
		t.Error("nil handler accepted")
	}
	var nilCore *command.Core
	if _, err := nilCore.Wrap(commandtest.NewHandler("test.a")); err == nil {
		t.Error("nil core accepted")
	}
}

// A tool's activity names one of its own arguments, read as text: a typo
// fails at startup, never in the thread (F1-8).
func TestWrapRefusesAnActivityObjectOutsideTheSchema(t *testing.T) {
	core := newCore(t)
	schema := `{"type":"object","properties":{"subject":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}},` +
		`"count":{"type":"integer"},"ids":{"type":"array","items":{"type":"integer"}}}}`
	handler := func(object string) *commandtest.Handler {
		tool := commandtest.NewHandler("test.a")
		tool.Schema = schema
		tool.Activity = &command.Activity{Object: object}
		return tool
	}
	for _, object := range []string{"subjet", "count", "ids"} {
		t.Run("refused "+object, func(t *testing.T) {
			if _, err := core.Wrap(handler(object)); err == nil {
				t.Errorf("the object %q was accepted", object)
			}
		})
	}
	for _, object := range []string{"subject", "paths", ""} {
		t.Run("accepted "+object, func(t *testing.T) {
			wrapped, err := core.Wrap(handler(object))
			if err != nil {
				t.Fatalf("the object %q was refused: %v", object, err)
			}
			if got := wrapped.Spec().Activity; got == nil || got.Object != object {
				t.Errorf("activity = %+v, want the object %q", got, object)
			}
		})
	}
}

// Neither a module nor an MCP server can set an approval level: the Handler
// contract holds only Spec, Effects and Run, and nothing in Spec or Effects
// carries a level.
func TestHandlerCannotDeclareLevel(t *testing.T) {
	handler := reflect.TypeFor[command.Handler]()
	want := map[string]bool{"Spec": true, "Effects": true, "Run": true}
	if handler.NumMethod() != len(want) {
		t.Fatalf("Handler has %d methods, want %d", handler.NumMethod(), len(want))
	}
	for i := range handler.NumMethod() {
		if m := handler.Method(i); !want[m.Name] {
			t.Errorf("unexpected method in Handler: %s", m.Name)
		}
	}
	level := reflect.TypeFor[ports.PermissionLevel]()
	for _, typ := range []reflect.Type{reflect.TypeFor[command.Spec](), reflect.TypeFor[command.Effects]()} {
		for i := range typ.NumField() {
			if f := typ.Field(i); f.Type == level {
				t.Errorf("%s.%s carries an approval level", typ.Name(), f.Name)
			}
		}
	}
}
