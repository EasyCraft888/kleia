package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/cucumber/godog"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/easycraft/kleia/internal/adapters/sqlite"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/domain/session"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/llmtest"
)

// Steps of the backend gate (E21-2): the chat and the lock services bound as
// Desktop.Bind binds them (wails.Services.Bound), on Wails' own binding
// layer, over the lock of the domain of lock_passphrase_steps_test.go, a
// conversation store in memory and a model double.

type lockGateWorld struct {
	store    *sqlite.Store
	llm      *llmtest.LLM
	services wails.Services
	bound    boundWorld
}

var lockg *lockGateWorld

// conversations is the conversation store of the scenario, in memory.
func (w *lockGateWorld) conversations(ctx context.Context) (*sqlite.Store, error) {
	if w.store == nil {
		store, err := sqlite.Open(ctx, ":memory:")
		if err != nil {
			return nil, err
		}
		w.store = store
	}
	return w.store, nil
}

// lockCall binds the services and calls the method of instance with the
// JSON arguments, returning what the bindings return.
func lockCall(services wails.Services, instance any, method string, args ...string) (any, error) {
	wailsApp.Do(func() { application.New(application.Options{Name: wails.AppName, MarshalError: wails.MarshalError}) })
	b := application.NewBindings(wails.MarshalError, nil)
	for _, service := range services.Bound() {
		if err := b.Add(service); err != nil {
			return nil, err
		}
	}
	typ := reflect.TypeOf(instance).Elem()
	m := b.Get(&application.CallOptions{MethodName: typ.PkgPath() + "." + typ.Name() + "." + method})
	if m == nil {
		return nil, fmt.Errorf("%s.%s is not bound", typ.Name(), method)
	}
	raw := make([]json.RawMessage, 0, len(args))
	for _, a := range args {
		raw = append(raw, json.RawMessage(a))
	}
	return m.Call(context.Background(), raw)
}

func initLockGate(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lockg = &lockGateWorld{}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if lockg.store != nil {
			err = errors.Join(err, lockg.store.Close())
		}
		return ctx, err
	})

	step(sc, `^the owner has a conversation "([^"]+)" titled "([^"]+)"$`, func(ctx context.Context, id, title string) error {
		store, err := lockg.conversations(ctx)
		if err != nil {
			return err
		}
		return store.Save(ctx, ports.Conversation{ID: ports.ConversationID(id), Title: title, CreatedAt: lockClock, UpdatedAt: lockClock})
	})
	step(sc, `^the chat and the lock services are bound to the window$`, func(ctx context.Context) error {
		l, err := lockp.running(ctx)
		if err != nil {
			return err
		}
		if _, err := lockg.conversations(ctx); err != nil {
			return err
		}
		lockg.llm = llmtest.New(llmtest.Text("Hello, how can I help?"))
		m, err := session.New(session.Deps{Store: lockg.store, Models: fixedModels{llm: lockg.llm}})
		if err != nil {
			return err
		}
		lockg.services = wails.Services{
			Chat: wails.NewChatService(m, lockg.store, nil, nil, nil),
			Lock: wails.NewLockService(l, lockp.config),
		}
		lockg.bound.services = lockg.services
		return nil
	})

	step(sc, `^the interface sends "([^"]*)" in the conversation "([^"]+)" through the bindings$`,
		func(text, id string) error {
			quoted, err := json.Marshal(text)
			if err != nil {
				return err
			}
			// The rejection is read by the Then steps; a send that goes
			// through fails them.
			if err := lockg.bound.call(lockg.services.Chat, "Send", `"`+id+`"`, string(quoted), `""`, `[]`); err != nil {
				lockg.bound.sent, lockg.bound.cause = []byte(err.Error()), nil
			}
			return nil
		})

	step(sc, `^the send is rejected with the error code "([^"]+)"$`, func(code string) error {
		if lockg.bound.cause == nil {
			return fmt.Errorf("the send was not rejected with an error payload: %s", lockg.bound.sent)
		}
		return lockg.bound.code(code)
	})
	step(sc, `^the chat model received no request$`, func() error {
		if n := len(lockg.llm.Requests()); n > 0 {
			return fmt.Errorf("the model received %d requests", n)
		}
		return nil
	})
	step(sc, `^the conversation "([^"]+)" still holds no message$`, func(ctx context.Context, id string) error {
		c, err := lockg.store.Load(ctx, ports.ConversationID(id))
		if err != nil {
			return err
		}
		if n := len(c.Messages); n > 0 {
			return fmt.Errorf("the conversation %s holds %d messages", id, n)
		}
		return nil
	})
	step(sc, `^the lock service still answers through the bindings that Kleia is (locked|unlocked)$`,
		func(decision string) error {
			got, err := lockCall(lockg.services, lockg.services.Lock, "State")
			if err != nil {
				return fmt.Errorf("the lock service refused State: %s", err.Error())
			}
			data, err := json.Marshal(got)
			if err != nil {
				return err
			}
			var state map[string]any
			if err := json.Unmarshal(data, &state); err != nil {
				return fmt.Errorf("state %s: %w", data, err)
			}
			for _, v := range state {
				if v == decision {
					return nil
				}
			}
			return fmt.Errorf("the lock service answered %s, expected the decision %q", data, decision)
		})
}
