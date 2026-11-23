package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/locktest"
)

// Steps of the local unlock contract (E21-1, ADR "local unlock"): the
// transition table of ports.Lock, held on its scripted fake locktest, and the
// lock.* codes of the catalogue with their en and fr strings.

const (
	// lockPassphrase is the owner's passphrase in every lock scenario.
	lockPassphrase = "correct horse battery"
	// lockNextPassphrase is the passphrase a change asks for.
	lockNextPassphrase = "staple horse battery"
	// lockTOTPCode is the code typed to confirm a TOTP enrollment.
	lockTOTPCode = "123456"
	// lockPromptReason is the text of the operating-system prompt.
	lockPromptReason = "unlock Kleia"
)

// lockFake is the scripted fake as the steps use it: the port, and Set to
// place it at a decision.
type lockFake interface {
	ports.Lock
	Set(ports.LockState)
}

type lockContractWorld struct {
	lock lockFake
	err  error
}

var lockc *lockContractWorld

// lockActions maps the actor's wording to the port's methods, each called
// with the owner's credentials.
var lockActions = map[string]func(context.Context, ports.Lock) error{
	"declines the lock": func(ctx context.Context, l ports.Lock) error { return l.Decline(ctx) },
	"sets a passphrase": func(ctx context.Context, l ports.Lock) error {
		return l.SetPassphrase(ctx, lockPassphrase)
	},
	"unlocks":   func(ctx context.Context, l ports.Lock) error { return l.Unlock(ctx, lockCredentials()) },
	"locks now": func(ctx context.Context, l ports.Lock) error { return l.LockNow(ctx) },
	"changes the passphrase": func(ctx context.Context, l ports.Lock) error {
		return l.ChangePassphrase(ctx, lockCredentials(), lockNextPassphrase)
	},
	"disables the lock": func(ctx context.Context, l ports.Lock) error { return l.Disable(ctx, lockCredentials()) },
	"begins a TOTP enrollment": func(ctx context.Context, l ports.Lock) error {
		_, err := l.BeginTOTP(ctx, lockCredentials())
		return err
	},
	"confirms the TOTP enrollment": func(ctx context.Context, l ports.Lock) error {
		_, err := l.ConfirmTOTP(ctx, lockTOTPCode)
		return err
	},
	"begins a platform enrollment": func(ctx context.Context, l ports.Lock) error {
		return l.BeginPlatform(ctx, lockCredentials())
	},
	"confirms the platform enrollment": func(ctx context.Context, l ports.Lock) error {
		_, err := l.ConfirmPlatform(ctx, lockPromptReason)
		return err
	},
	"clears the second factor": func(ctx context.Context, l ports.Lock) error {
		return l.ClearFactor(ctx, lockCredentials())
	},
}

// lockActionPattern matches exactly the actions of lockActions.
func lockActionPattern() string {
	words := make([]string, 0, len(lockActions))
	for action := range lockActions {
		words = append(words, regexp.QuoteMeta(action))
	}
	slices.Sort(words)
	return strings.Join(words, "|")
}

func lockCredentials() ports.LockCredentials {
	return ports.LockCredentials{Passphrase: lockPassphrase}
}

func initLockContract(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lockc = &lockContractWorld{lock: locktest.New()}
		return ctx, nil
	})

	step(sc, `^the lock is (undecided|open|locked|unlocked)$`, func(decision string) {
		lockc.lock.Set(ports.LockState{Decision: ports.LockDecision(decision)})
	})
	step(sc, `^the user has begun a TOTP enrollment$`, func(ctx context.Context) error {
		return lockc.run(ctx, "begins a TOTP enrollment")
	})
	step(sc, `^the user has locked and unlocked the app again$`, func(ctx context.Context) error {
		if err := lockc.run(ctx, "locks now"); err != nil {
			return err
		}
		return lockc.run(ctx, "unlocks")
	})

	step(sc, `^the user (`+lockActionPattern()+`)$`,
		func(ctx context.Context, action string) error {
			do, err := lookup(lockActions, "lock action", action)
			if err != nil {
				return err
			}
			lockc.err = do(ctx, lockc.lock)
			return nil
		})

	step(sc, `^the lock accepts it$`, func() error {
		if lockc.err != nil {
			return fmt.Errorf("the lock refused it: %w", lockc.err)
		}
		return nil
	})
	step(sc, `^the lock refuses it with the code "([^"]+)"$`, func(code string) error {
		_, err := lockc.refused(code)
		return err
	})
	step(sc, `^the lock refuses it with the code "([^"]+)" and the parameter "([^"]+)" = "([^"]+)"$`,
		func(code, key, value string) error {
			coded, err := lockc.refused(code)
			if err != nil {
				return err
			}
			if got := coded.Params[key]; got != value {
				return fmt.Errorf("parameter %q is %q, expected %q (%s)", key, got, value, coded.Error())
			}
			return nil
		})
	decisionIs := func(decision string) error {
		if got := lockc.lock.State().Decision; got != ports.LockDecision(decision) {
			return fmt.Errorf("the lock is %q, expected %q", got, decision)
		}
		return nil
	}
	step(sc, `^the lock is still (undecided|open|locked|unlocked)$`, decisionIs)
	step(sc, `^the lock is now (undecided|open|locked|unlocked)$`, decisionIs)

	step(sc, `^the catalogue holds these codes, each with an "([^"]+)" and a "([^"]+)" string:$`,
		func(first, second string, table *godog.Table) error {
			return expectCodesTranslated(table, first, second)
		})
}

// run plays an action of the scenery, which must be accepted.
func (w *lockContractWorld) run(ctx context.Context, action string) error {
	do, err := lookup(lockActions, "lock action", action)
	if err != nil {
		return err
	}
	if err := do(ctx, w.lock); err != nil {
		return fmt.Errorf("the user %s: %w", action, err)
	}
	return nil
}

// refused checks the last action failed with the code, and returns it.
func (w *lockContractWorld) refused(code string) (*errcode.Error, error) {
	if w.err == nil {
		return nil, fmt.Errorf("the lock accepted it, expected the code %q", code)
	}
	coded, ok := errcode.As(w.err)
	if !ok {
		return nil, fmt.Errorf("the lock refused it without a code: %w", w.err)
	}
	if coded.Code != errcode.Code(code) {
		return nil, fmt.Errorf("the lock refused it with %q, expected %q", coded.Error(), code)
	}
	return coded, nil
}

// expectCodesTranslated checks each code of the table is in the catalogue and
// has a string errors.<code> in each locale.
func expectCodesTranslated(table *godog.Table, locales ...string) error {
	if len(table.Rows) < 2 {
		return errors.New("the table lists no code")
	}
	catalogue := errcode.Catalogue()
	trees := make(map[string]map[string]any, len(locales))
	dir := filepath.Join("..", "..", "frontend", "src", "shared", "i18n", "locales")
	for _, locale := range locales {
		data, err := os.ReadFile(filepath.Join(dir, locale+".json"))
		if err != nil {
			return err
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			return fmt.Errorf("%s.json: %w", locale, err)
		}
		trees[locale] = tree
	}
	var missing []string
	for _, row := range table.Rows[1:] {
		code := row.Cells[0].Value
		if !slices.Contains(catalogue, errcode.Code(code)) {
			missing = append(missing, code+" (not in the catalogue)")
		}
		for _, locale := range locales {
			var node any = trees[locale]
			for _, part := range strings.Split("errors."+code, ".") {
				m, _ := node.(map[string]any)
				node = m[part]
			}
			if s, _ := node.(string); s == "" {
				missing = append(missing, code+" (no "+locale+" string)")
			}
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing: %s", strings.Join(missing, ", "))
	}
	return nil
}
