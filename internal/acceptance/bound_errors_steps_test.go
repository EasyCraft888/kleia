package acceptance_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/adapters/notesfs"
	"github.com/easycraft/kleia/internal/adapters/skillfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/email"
	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the coded errors through every bound service (E7-15). The
// services are bound as Desktop.Bind binds them (wails.Services.Bound), on
// Wails' own binding layer, and called by method name with JSON arguments,
// as the runtime calls them. What the interface receives is the JSON of the
// rejection: its cause is the payload the frontend reads.

// boundWorld holds the services of a scenario and the last rejection.
type boundWorld struct {
	root     string
	notes    *notesfs.Store
	services wails.Services
	sent     []byte
	cause    json.RawMessage
	// each is the rejection of every bound service, by service.
	each []boundRejection
}

type boundRejection struct {
	service string
	sent    []byte
	cause   json.RawMessage
}

// wailsApp gives Wails' binding layer the global application it logs
// through: one per run, never started.
var wailsApp sync.Once

func (w *boundWorld) notesStore() *notesfs.Store {
	if w.notes == nil {
		w.notes = notesfs.New(notesfs.Deps{
			Dir: filepath.Join(w.root, "notes"), Now: func() time.Time { return notesClock }, Random: &counter{},
		})
	}
	return w.notes
}

// call binds the services of the scenario and calls the method of instance
// with the JSON arguments; the call must be rejected.
func (w *boundWorld) call(instance any, method string, args ...string) error {
	wailsApp.Do(func() { application.New(application.Options{Name: wails.AppName, MarshalError: wails.MarshalError}) })
	b := application.NewBindings(wails.MarshalError, nil)
	for _, service := range w.services.Bound() {
		if err := b.Add(service); err != nil {
			return err
		}
	}
	typ := reflect.TypeOf(instance).Elem()
	m := b.Get(&application.CallOptions{MethodName: typ.PkgPath() + "." + typ.Name() + "." + method})
	if m == nil {
		return fmt.Errorf("%s.%s is not bound", typ.Name(), method)
	}
	raw := make([]json.RawMessage, 0, len(args))
	for _, a := range args {
		raw = append(raw, json.RawMessage(a))
	}
	_, err := m.Call(context.Background(), raw)
	var cerr *application.CallError
	if err == nil {
		return fmt.Errorf("%s.%s was not rejected", typ.Name(), method)
	}
	if !errors.As(err, &cerr) {
		return fmt.Errorf("%s.%s was not rejected with a CallError: %w", typ.Name(), method, err)
	}
	if w.sent, err = json.Marshal(cerr); err != nil {
		return err
	}
	var r struct {
		Cause json.RawMessage `json:"cause"`
	}
	if err := json.Unmarshal(w.sent, &r); err != nil {
		return err
	}
	w.cause = r.Cause
	return nil
}

// payload is the cause of the rejection, read key for key as the frontend
// reads it: "code", "params", "fields", nothing else.
func (w *boundWorld) payload() (map[string]any, error) {
	var got map[string]any
	if err := json.Unmarshal(w.cause, &got); err != nil {
		return nil, fmt.Errorf("cause %s: %w", w.cause, err)
	}
	for key := range got {
		if key != "code" && key != "params" && key != "fields" {
			return nil, fmt.Errorf("rejected with %s, not the error payload", w.sent)
		}
	}
	return got, nil
}

func (w *boundWorld) code(want string) error {
	got, err := w.payload()
	if err != nil {
		return err
	}
	if got["code"] != want {
		return fmt.Errorf("rejected with %s, want the code %q", w.sent, want)
	}
	return nil
}

func initBoundErrors(sc *godog.ScenarioContext) {
	var w *boundWorld
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		root, err := os.MkdirTemp("", "kleia-bound-")
		w = &boundWorld{root: root}
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		return ctx, errors.Join(err, os.RemoveAll(w.root))
	})
	initBoundErrorsGiven(sc, func() *boundWorld { return w })
	initBoundErrorsWhen(sc, func() *boundWorld { return w })

	step(sc, `^the bindings reject the call with the error code "([^"]+)"$`, func(code string) error { return w.code(code) })
	step(sc, `^the rejection has the parameter "([^"]+)" set to "([^"]*)"$`, func(key, value string) error {
		got, err := w.payload()
		if err != nil {
			return err
		}
		params, _ := got["params"].(map[string]any)
		if params[key] != value {
			return fmt.Errorf("rejected with %s, want %s=%s", w.sent, key, value)
		}
		return nil
	})
	step(sc, `^the rejection sent to the interface does not contain the notes folder$`, func() error {
		if strings.Contains(string(w.sent), w.root) {
			return fmt.Errorf("the rejection leaks the path: %s", w.sent)
		}
		return nil
	})
	step(sc, `^every bound service rejects the call with the error payload code "([^"]+)"$`, func(code string) error {
		var wrong []string
		for _, r := range w.each {
			w.sent, w.cause = r.sent, r.cause
			if err := w.code(code); err != nil {
				wrong = append(wrong, r.service+": "+err.Error())
			}
		}
		if len(wrong) > 0 {
			return errors.New(strings.Join(wrong, "\n"))
		}
		return nil
	})
}

func initBoundErrorsGiven(sc *godog.ScenarioContext, world func() *boundWorld) {
	step(sc, `^the note "([^"]+)" was changed on disk since the editor loaded it$`, func(id string) error {
		w := world()
		dir := filepath.Join(w.root, "notes")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		note := "---\nid: " + id + "\ntitle: Garden\ncreated: 2026-11-20T10:00:00Z\nupdated: 2026-11-21T10:00:00Z\n---\nPlant the tulips.\n"
		w.services.Notes = wails.NewNotesService(w.notesStore(), nil)
		return os.WriteFile(filepath.Join(dir, "garden.md"), []byte(note), 0o600)
	})
	step(sc, `^no email account is configured for the bindings$`, func() {
		w := world()
		w.services.Email = wails.NewEmailService(email.NewInbox(email.Deps{
			Settings: func() ports.Settings { return ports.Settings{} },
		}))
	})
	step(sc, `^local transcription is not available to the bindings$`, func() {
		world().services.Dictation = wails.NewDictationService(nil, nil)
	})
	step(sc, `^the notes folder cannot be read by the bindings$`, func() error {
		w := world()
		w.services.Notes = wails.NewNotesService(w.notesStore(), nil)
		// A file where the folder should be: reading it fails with its path.
		return os.WriteFile(filepath.Join(w.root, "notes"), []byte("x"), 0o600)
	})
}

func initBoundErrorsWhen(sc *godog.ScenarioContext, world func() *boundWorld) {
	step(sc, `^the interface saves the note "([^"]+)" through the bindings$`, func(id string) error {
		w := world()
		return w.call(w.services.Notes, "Update", `"`+id+`"`, `null`, `"Plant the roses.\n"`, `"2026-11-20T10:00:00Z"`)
	})
	step(sc, `^the interface saves a new skill "([^"]+)" without a description through the bindings$`, func(name string) error {
		w := world()
		w.services.Skills = wails.NewSkillsService(skillfs.New(skillfs.Deps{Dir: filepath.Join(w.root, "skills")}))
		draft, err := json.Marshal(wails.SkillDraft{Name: name, Instructions: "Write the brief.\n"})
		if err != nil {
			return err
		}
		return w.call(w.services.Skills, "Save", `""`, string(draft))
	})
	step(sc, `^the interface opens the inbox through the bindings$`, func() error {
		w := world()
		return w.call(w.services.Email, "List", `50`)
	})
	step(sc, `^the interface transcribes a recording through the bindings$`, func() error {
		w := world()
		return w.call(w.services.Dictation, "Transcribe", `"`+base64.StdEncoding.EncodeToString(webmRecording)+`"`)
	})
	step(sc, `^the interface lists the notes through the bindings$`, func() error {
		w := world()
		return w.call(w.services.Notes, "List")
	})
	step(sc, `^the interface calls every bound service with an argument it cannot read$`, func() error {
		return callEveryService(world())
	})
}

// callEveryService binds one of each service of wails.Services and calls,
// on each, a method taking an argument with an unreadable one: Wails
// rejects it through the service's error marshaller. A service whose
// methods take no argument is checked by the adapter's unit test.
func callEveryService(w *boundWorld) error {
	v := reflect.ValueOf(&w.services).Elem()
	for i := range v.NumField() {
		v.Field(i).Set(reflect.New(v.Field(i).Type().Elem()))
	}
	if got := len(w.services.Bound()); got != v.NumField() {
		return fmt.Errorf("%d services bound, want the %d of Services", got, v.NumField())
	}
	ctx := reflect.TypeFor[context.Context]()
	for i := range v.NumField() {
		instance := v.Field(i).Interface()
		typ := reflect.TypeOf(instance)
		for j := range typ.NumMethod() {
			m := typ.Method(j)
			args := m.Type.NumIn() - 1
			if args > 0 && m.Type.In(1) == ctx {
				args--
			}
			if args == 0 || m.Name == "ServiceStartup" || m.Name == "ServeHTTP" {
				continue
			}
			unreadable := make([]string, args)
			for k := range unreadable {
				unreadable[k] = "!"
			}
			if err := w.call(instance, m.Name, unreadable...); err != nil {
				return err
			}
			w.each = append(w.each, boundRejection{service: typ.Elem().Name() + "." + m.Name, sent: w.sent, cause: w.cause})
			break
		}
	}
	return nil
}
