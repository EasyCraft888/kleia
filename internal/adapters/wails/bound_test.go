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

// is tells whether the cause is exactly the JSON of want, key for key: the
// frontend reads "code", not "Code" (encoding/json would accept both).
func (r rejection) is(want wails.ErrorPayload) bool {
	b, err := json.Marshal(want)
	if err != nil {
		return false
	}
	var got, expected any
	if json.Unmarshal(r.Cause, &got) != nil || json.Unmarshal(b, &expected) != nil {
		return false
	}
	return reflect.DeepEqual(got, expected)
}

// bindings binds the services as Desktop.Bind does, on Wails' own binding
// layer, with the application's Options.MarshalError.
func bindings(t *testing.T, s wails.Services) *application.Bindings {
	t.Helper()
	// Bindings.Add logs through the global application.
	application.New(application.Options{Name: wails.AppName, MarshalError: wails.MarshalError})
	b := application.NewBindings(wails.MarshalError, nil)
	for _, service := range s.Bound() {
		if err := b.Add(service); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// call calls a bound method by name with JSON arguments, as the runtime
// does, and returns the rejection the frontend receives.
func call(t *testing.T, b *application.Bindings, instance any, method string, args ...string) rejection {
	t.Helper()
	m := b.Get(&application.CallOptions{MethodName: fqn(instance, method)})
	if m == nil {
		t.Fatalf("%s is not bound", fqn(instance, method))
	}
	raw := make([]json.RawMessage, 0, len(args))
	for _, a := range args {
		raw = append(raw, json.RawMessage(a))
	}
	_, err := m.Call(context.Background(), raw)
	var cerr *application.CallError
	if !errors.As(err, &cerr) {
		t.Fatalf("%s: not rejected with a CallError: %v", method, err)
	}
	sent, err := json.Marshal(cerr)
	if err != nil {
		t.Fatal(err)
	}
	r := rejection{raw: sent}
	if err := json.Unmarshal(sent, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// fqn is the name Wails binds a method under.
func fqn(instance any, method string) string {
	typ := reflect.TypeOf(instance).Elem()
	return typ.PkgPath() + "." + typ.Name() + "." + method
}

func TestABoundMethodRejectsACodedErrorWithItsFields(t *testing.T) {
	svc, _, _ := newKnowledgeService(t, nil, nil)
	b := bindings(t, wails.Services{Knowledge: svc})
	got := call(t, b, svc, "SetEmbedder", `{"provider":"openai","model":" ","dimensions":0}`)
	want := wails.ErrorPayload{Code: errcode.KnowledgeInvalidEmbedder, Fields: []errcode.FieldError{
		{InstancePath: "/model", Keyword: "required"},
		{InstancePath: "/dimensions", Keyword: "minimum", Params: map[string]string{"limit": "1"}},
	}}
	if got.Kind != string(application.RuntimeError) || !got.is(want) {
		t.Fatalf("rejected with %s, want the cause %+v", got.raw, want)
	}
}

func TestABoundMethodRejectsACodedErrorWithItsParams(t *testing.T) {
	svc := wails.NewQuestionService(nil)
	b := bindings(t, wails.Services{Questions: svc})
	got := call(t, b, svc, "Answer", `"q9"`, `"decline"`, `null`)
	want := wails.ErrorPayload{Code: errcode.QuestionNotFound, Params: map[string]string{"id": "q9"}}
	if !got.is(want) {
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
	v := reflect.ValueOf(&all).Elem()
	for i := range v.NumField() {
		v.Field(i).Set(reflect.New(v.Field(i).Type().Elem()))
	}
	bound := all.Bound()
	if len(bound) != v.NumField() {
		t.Fatalf("%d services bound, want the %d of Services", len(bound), v.NumField())
	}
	marshaller := reflect.ValueOf(wails.MarshalError).Pointer()
	for _, service := range bound {
		// Wails keeps the options unexported: read, never written.
		got := reflect.ValueOf(service).FieldByName("options").FieldByName("MarshalError")
		if got.IsNil() || got.Pointer() != marshaller {
			t.Errorf("%T is bound without MarshalError", service.Instance())
		}
	}
	b := bindings(t, all)
	for i := range v.NumField() {
		instance := v.Field(i).Interface()
		method, ok := methodWithArgument(instance)
		if !ok {
			continue
		}
		args := slices.Repeat([]string{"!"}, method.args)
		got := call(t, b, instance, method.name, args...)
		if !got.is(wails.ErrorPayload{Code: errcode.Internal}) {
			t.Errorf("%T.%s: rejected with %s, want the cause {\"code\":\"internal\"}", instance, method.name, got.raw)
		}
	}
}

type boundMethod struct {
	name string
	args int
}

// methodWithArgument is an exported method of instance taking at least one
// argument besides a context, with the number of those arguments.
func methodWithArgument(instance any) (boundMethod, bool) {
	ctx := reflect.TypeFor[context.Context]()
	typ := reflect.TypeOf(instance)
	internal := []string{"ServiceName", "ServiceStartup", "ServiceShutdown", "ServeHTTP"}
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		if slices.Contains(internal, m.Name) {
			continue
		}
		args := m.Type.NumIn() - 1
		if args > 0 && m.Type.In(1) == ctx {
			args--
		}
		if args > 0 {
			return boundMethod{name: m.Name, args: args}, true
		}
	}
	return boundMethod{}, false
}

// internalMethods are the methods Wails never binds.
var internalMethods = []string{"ServiceName", "ServiceStartup", "ServiceShutdown", "ServeHTTP"}

// TestEveryBoundMethodIsGated calls every exported method of every bound
// service but the lock service, through Wails' bindings, with zero-value
// arguments and the lock locked: each one must answer exactly lock.locked
// (ADR 0042). A method without an error return cannot be refused, and
// fails the test.
func TestEveryBoundMethodIsGated(t *testing.T) {
	var all wails.Services
	v := reflect.ValueOf(&all).Elem()
	for i := range v.NumField() {
		v.Field(i).Set(reflect.New(v.Field(i).Type().Elem()))
	}
	all.Lock = wails.NewLockService(lockedFake(), nil)
	b := bindings(t, all)
	ctx, errType := reflect.TypeFor[context.Context](), reflect.TypeFor[error]()
	checked := 0
	for _, service := range all.Bound() {
		instance := service.Instance()
		if instance == any(all.Lock) {
			continue
		}
		typ := reflect.TypeOf(instance)
		for i := range typ.NumMethod() {
			m := typ.Method(i)
			if slices.Contains(internalMethods, m.Name) {
				continue
			}
			if m.Type.NumOut() == 0 || m.Type.Out(m.Type.NumOut()-1) != errType {
				t.Errorf("%T.%s has no error return: the gate cannot refuse it", instance, m.Name)
				continue
			}
			var args []string
			for in := 1; in < m.Type.NumIn(); in++ {
				if in == 1 && m.Type.In(in) == ctx {
					continue
				}
				zero, err := json.Marshal(reflect.Zero(m.Type.In(in)).Interface())
				if err != nil {
					t.Fatal(err)
				}
				args = append(args, string(zero))
			}
			if got := call(t, b, instance, m.Name, args...); !got.is(wails.ErrorPayload{Code: errcode.LockLocked}) {
				t.Errorf("%T.%s: rejected with %s, want the cause {\"code\":\"lock.locked\"}", instance, m.Name, got.raw)
			}
			checked++
		}
	}
	if checked < 100 {
		t.Fatalf("%d methods checked: the services were not all bound", checked)
	}
}

// TestTheLockServiceAnswersWhileLocked: the window reads the state of a
// locked Kleia through the bindings, to show the unlock screen.
func TestTheLockServiceAnswersWhileLocked(t *testing.T) {
	svc := wails.NewLockService(lockedFake(), nil)
	b := bindings(t, wails.Services{Lock: svc})
	m := b.Get(&application.CallOptions{MethodName: fqn(svc, "State")})
	got, err := m.Call(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(got); string(data) != `{"decision":"locked","factor":"none","platform":"none"}` {
		t.Fatalf("state %s", data)
	}
}
