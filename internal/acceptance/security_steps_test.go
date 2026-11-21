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

// Étapes du noyau de sécurité : Command (E2-2), politique (E2-4).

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

	// Command vide.
	sc.Step(`^une Command qui n'a pas été construite par le cœur$`, func() {
		security.cmd = &command.Command{}
	})
	sc.Step(`^on tente de l'exécuter$`, func(ctx context.Context) {
		security.result, security.execErr = security.cmd.Execute(ctx, command.Invocation{}, nil)
	})
	sc.Step(`^elle refuse de s'exécuter$`, func() error {
		if !errors.Is(security.execErr, command.ErrInvalidCommand) {
			return fmt.Errorf("erreur %w, attendu ErrInvalidCommand", security.execErr)
		}
		if security.result.Status != command.StatusFailed {
			return fmt.Errorf("issue %q", security.result.Status)
		}
		return nil
	})
	sc.Step(`^elle ne peut pas être enregistrée dans le registre$`, func() error {
		if err := registry.New().Register(security.cmd); err == nil {
			return errors.New("le registre a accepté une Command vide")
		}
		return nil
	})

	// Politique.
	sc.Step(`^une configuration sans aucune règle$`, func() error {
		if len(world.rules) != 0 {
			return fmt.Errorf("%d règle(s) déjà déclarée(s)", len(world.rules))
		}
		return nil
	})
	sc.Step(`^le niveau de "([^"]+)" est "([^"]+)", (?:fixé par la règle "([^"]+)"|sans règle appliquée)$`,
		func(tool, word, rule string) error {
			want, err := lookup(levels, "niveau", word)
			if err != nil {
				return err
			}
			p, err := policy.New(world.rules)
			if err != nil {
				return fmt.Errorf("politique : %w", err)
			}
			got := p.Level(tool)
			if got.Level != want || got.Pattern != rule {
				return fmt.Errorf("niveau %q fixé par %q, attendu %q fixé par %q", got.Level, got.Pattern, want, rule)
			}
			return nil
		})
	sc.Step(`^le contrat d'un outil ne permet pas de déclarer un niveau de validation$`, handlerContractHasNoLevel)
}

// handlerContractHasNoLevel vérifie que ni un module ni un plugin ne peut
// fixer de niveau : le contrat Handler se limite à Spec, Effects et Run, et
// ni Spec ni Effects ne contient de niveau de validation.
func handlerContractHasNoLevel() error {
	handler := reflect.TypeFor[command.Handler]()
	var methods []string
	for i := range handler.NumMethod() {
		methods = append(methods, handler.Method(i).Name)
	}
	if !reflect.DeepEqual(methods, []string{"Effects", "Run", "Spec"}) {
		return fmt.Errorf("méthodes du contrat Handler : %v", methods)
	}
	level := reflect.TypeFor[ports.PermissionLevel]()
	for _, typ := range []reflect.Type{reflect.TypeFor[command.Spec](), reflect.TypeFor[command.Effects]()} {
		for i := range typ.NumField() {
			if f := typ.Field(i); f.Type == level {
				return fmt.Errorf("%s.%s permet de déclarer un niveau", typ.Name(), f.Name)
			}
		}
	}
	return nil
}
