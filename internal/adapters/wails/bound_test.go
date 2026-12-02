package wails_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

// rejection is a failed call as the frontend receives it: the JSON of
// Wails' CallError, whose cause the frontend reads (toAppError).
type rejection struct {
	Kind  string          `json:"kind"`
	Cause json.RawMessage `json:"cause"`
	raw   []byte
}

// matches tells whether the cause matches exactly the JSON of want, key for key: the
// frontend reads "code", not "Code" (encoding/json would accept both).
func (refusal rejection) matches(want wails.ErrorPayload) bool {
	encoded, err := json.Marshal(want)
	if err != nil {
		return false
	}
	var got, expected any
	if json.Unmarshal(refusal.Cause, &got) != nil || json.Unmarshal(encoded, &expected) != nil {
		return false
	}
	return reflect.DeepEqual(got, expected)
}

// bindings binds the services as Desktop.Bind does, on Wails' own binding
// layer, with the application's Options.MarshalError.
func bindings(t *testing.T, services wails.Services) *application.Bindings {
	t.Helper()
	// Bindings.Add logs through the global application.
	application.New(application.Options{Name: wails.AppName, MarshalError: wails.MarshalError})
	bindings := application.NewBindings(wails.MarshalError, nil)
	for _, service := range services.Bound() {
		if err := bindings.Add(service); err != nil {
			t.Fatal(err)
		}
	}
	return bindings
}

// call calls a bound method by name with JSON arguments, as the runtime
// does, and returns the rejection the frontend receives.
func call(t *testing.T, bindings *application.Bindings, instance any, method string, arguments ...string) rejection {
	t.Helper()
	bound := bindings.Get(&application.CallOptions{MethodName: qualifiedName(instance, method)})
	if bound == nil {
		t.Fatalf("%s is not bound", qualifiedName(instance, method))
	}
	raw := make([]json.RawMessage, 0, len(arguments))
	for _, argument := range arguments {
		raw = append(raw, json.RawMessage(argument))
	}
	_, err := bound.Call(context.Background(), raw)
	var callError *application.CallError
	if !errors.As(err, &callError) {
		t.Fatalf("%s: not rejected with a CallError: %v", method, err)
	}
	sent, err := json.Marshal(callError)
	if err != nil {
		t.Fatal(err)
	}
	refusal := rejection{raw: sent}
	if err := json.Unmarshal(sent, &refusal); err != nil {
		t.Fatal(err)
	}
	return refusal
}

// qualifiedName is the name Wails binds a method under.
func qualifiedName(instance any, method string) string {
	reflected := reflect.TypeOf(instance).Elem()
	return reflected.PkgPath() + "." + reflected.Name() + "." + method
}

func TestABoundMethodRejectsACodedErrorWithItsFields(t *testing.T) {
	service, _, _ := newKnowledgeService(t, nil, nil)
	bindings := bindings(t, wails.Services{Knowledge: service})
	got := call(t, bindings, service, "SetEmbedder", `{"provider":"openai","model":" ","dimensions":0}`)
	want := wails.ErrorPayload{Code: errcode.KnowledgeInvalidEmbedder, Fields: []errcode.FieldError{
		{InstancePath: "/model", Keyword: "required"},
		{InstancePath: "/dimensions", Keyword: "minimum", Params: map[string]string{"limit": "1"}},
	}}
	if got.Kind != string(application.RuntimeError) || !got.matches(want) {
		t.Fatalf("rejected with %s, want the cause %+v", got.raw, want)
	}
}

func TestABoundMethodRejectsACodedErrorWithItsParams(t *testing.T) {
	service := wails.NewQuestionService(nil)
	bindings := bindings(t, wails.Services{Questions: service})
	got := call(t, bindings, service, "Answer", `"q9"`, `"decline"`, `null`)
	want := wails.ErrorPayload{Code: errcode.QuestionNotFound, Params: map[string]string{"id": "q9"}}
	if !got.matches(want) {
		t.Fatalf("rejected with %s, want the cause %+v", got.raw, want)
	}
}

// TestEveryServiceIsBoundWithTheErrorMarshaller fails when a service of
// Services is not bound, or is bound without MarshalError. Every bound
// service carries MarshalError in its options; the ones whose methods take
// an argument are also called with one they cannot read, which Wails
// rejects through the service's error marshaller.
func TestEveryServiceIsBoundWithTheErrorMarshaller(t *testing.T) {
	var all wails.Services
	value := reflect.ValueOf(&all).Elem()
	for i := range value.NumField() {
		value.Field(i).Set(reflect.New(value.Field(i).Type().Elem()))
	}
	bound := all.Bound()
	if len(bound) != value.NumField() {
		t.Fatalf("%d services bound, want the %d of Services", len(bound), value.NumField())
	}
	marshaller := reflect.ValueOf(wails.MarshalError).Pointer()
	for _, service := range bound {
		// Wails keeps the options unexported: read, never written.
		got := reflect.ValueOf(service).FieldByName("options").FieldByName("MarshalError")
		if got.IsNil() || got.Pointer() != marshaller {
			t.Errorf("%T is bound without MarshalError", service.Instance())
		}
	}
	bindings := bindings(t, all)
	for i := range value.NumField() {
		instance := value.Field(i).Interface()
		method, ok := methodWithArgument(instance)
		if !ok {
			continue
		}
		arguments := slices.Repeat([]string{"!"}, method.arguments)
		got := call(t, bindings, instance, method.name, arguments...)
		if !got.matches(wails.ErrorPayload{Code: errcode.Internal}) {
			t.Errorf("%T.%s: rejected with %s, want the cause {\"code\":\"internal\"}", instance, method.name, got.raw)
		}
	}
}

type boundMethod struct {
	name      string
	arguments int
}

// methodWithArgument is an exported method of instance taking at least one
// argument besides a context, with the number of those arguments.
func methodWithArgument(instance any) (boundMethod, bool) {
	ctx := reflect.TypeFor[context.Context]()
	reflected := reflect.TypeOf(instance)
	internal := []string{"ServiceName", "ServiceStartup", "ServiceShutdown", "ServeHTTP"}
	for i := range reflected.NumMethod() {
		method := reflected.Method(i)
		if slices.Contains(internal, method.Name) {
			continue
		}
		arguments := method.Type.NumIn() - 1
		if arguments > 0 && method.Type.In(1) == ctx {
			arguments--
		}
		if arguments > 0 {
			return boundMethod{name: method.Name, arguments: arguments}, true
		}
	}
	return boundMethod{}, false
}
