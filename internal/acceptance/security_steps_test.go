package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/policy"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/registry"
)

// Steps of the security core: Command (E2-2), policy (E2-4).

type securityWorld struct {
	cmd     *command.Command
	result  command.Result
	execErr error
}

var security *securityWorld

func initSecurity(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		security = &securityWorld{}
		return ctx, nil
	})

	// Empty Command.
	step(sc, `^a Command that was not built by the core$`, func() {
		security.cmd = &command.Command{}
	})
	step(sc, `^we try to run it$`, func(ctx context.Context) {
		security.result, security.execErr = security.cmd.Execute(ctx, command.Invocation{}, nil)
	})
	step(sc, `^it refuses to run$`, func() error {
		if !errors.Is(security.execErr, command.ErrInvalidCommand) {
			return fmt.Errorf("error %w, expected ErrInvalidCommand", security.execErr)
		}
		if security.result.Status != command.StatusFailed {
			return fmt.Errorf("status %q", security.result.Status)
		}
		return nil
	})
	step(sc, `^it cannot be registered in the registry$`, func() error {
		if err := registry.New().Register(security.cmd); err == nil {
			return errors.New("the registry accepted an empty Command")
		}
		return nil
	})

	// Policy.
	step(sc, `^a configuration without any rule$`, func() error {
		if len(world.rules) != 0 {
			return fmt.Errorf("%d rule(s) already declared", len(world.rules))
		}
		return nil
	})
	step(sc, `^the level of "([^"]+)" is "([^"]+)", (?:set by the rule "([^"]+)"|with no rule applied)$`,
		func(tool, word, rule string) error {
			want, err := lookup(levels, "level", word)
			if err != nil {
				return err
			}
			p, err := policy.New(world.rules)
			if err != nil {
				return fmt.Errorf("policy: %w", err)
			}
			got := p.Level(tool)
			if got.Level != want || got.Pattern != rule {
				return fmt.Errorf("level %q set by %q, expected %q set by %q", got.Level, got.Pattern, want, rule)
			}
			return nil
		})
	step(sc, `^a tool's contract does not allow declaring a validation level$`, handlerContractHasNoLevel)
}

// handlerContractHasNoLevel checks that neither a module nor a plugin can set
// a level: the Handler contract is limited to Spec, Effects and Run, and
// neither Spec nor Effects holds a validation level.
func handlerContractHasNoLevel() error {
	handler := reflect.TypeFor[command.Handler]()
	var methods []string
	for i := range handler.NumMethod() {
		methods = append(methods, handler.Method(i).Name)
	}
	if !reflect.DeepEqual(methods, []string{"Effects", "Run", "Spec"}) {
		return fmt.Errorf("methods of the Handler contract: %v", methods)
	}
	level := reflect.TypeFor[ports.PermissionLevel]()
	for _, typ := range []reflect.Type{reflect.TypeFor[command.Spec](), reflect.TypeFor[command.Effects]()} {
		for i := range typ.NumField() {
			if f := typ.Field(i); f.Type == level {
				return fmt.Errorf("%s.%s allows declaring a level", typ.Name(), f.Name)
			}
		}
	}
	return nil
}
