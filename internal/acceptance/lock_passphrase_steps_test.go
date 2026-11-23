package acceptance_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/keyring"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/domain/lock"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/keychaintest"
)

// Steps of the passphrase lock (E21-2, ADR "local unlock"): the lock of the
// domain over the keychain double keychaintest, the settings file of
// yamlconfig in a temporary folder, and a clock fixed by the scenario. A
// restart is a new lock over the same keychain and the same settings file.

// lockClock is the reference time of every passphrase scenario; the steps
// move it forward, never the real clock.
var lockClock = time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)

// lockRefs are the keychain refs the lock owns.
var lockRefs = []ports.SecretRef{"lock/passphrase", "lock/factor", "lock/attempts"}

// lockArgon2idPrefix is the PHC prefix of the verifier the ADR fixes:
// Argon2id, 64 MiB, 3 iterations, parallelism 1.
const lockArgon2idPrefix = "$argon2id$v=19$m=65536,t=3,p=1$"

// lockWrongPassphrase is a passphrase that is not the owner's.
const lockWrongPassphrase = "wrong horse battery"

// lockHeld is what the keychain held under a ref.
type lockHeld struct {
	value string
	found bool
}

type lockPassphraseWorld struct {
	dir      string
	config   *yamlconfig.Store
	keychain *keychaintest.Keychain
	// system is the keychain of the operating system, when the scenario
	// starts Kleia on it; nil: the double.
	system ports.Keychain
	// platform is the authenticator of this machine, set by the platform
	// steps (E21-4).
	platform    ports.PlatformAuthenticator
	lock        ports.Lock
	now         time.Time
	lastFailure time.Time
	err         error
	// before is what the keychain held under each ref before the action.
	before map[ports.SecretRef]lockHeld
}

var lockp *lockPassphraseWorld

func (w *lockPassphraseWorld) settingsPath() string { return filepath.Join(w.dir, "config.yaml") }

// keychainPort is the keychain Kleia starts on.
func (w *lockPassphraseWorld) keychainPort() ports.Keychain {
	if w.system != nil {
		return w.system
	}
	return w.keychain
}

// start launches Kleia: the settings file is loaded, the lock is created
// over the keychain.
func (w *lockPassphraseWorld) start(ctx context.Context) error {
	w.config = yamlconfig.New(w.settingsPath())
	if _, err := w.config.Load(ctx); err != nil {
		return fmt.Errorf("loading the settings file: %w", err)
	}
	config := w.config
	w.lock = lock.New(lock.Deps{
		Keychain: w.keychainPort(),
		Declined: func() bool { return config.Current().Lock.Declined },
		SaveDeclined: func(declined bool) error {
			s := config.Current()
			s.Lock.Declined = declined
			return config.Save(s)
		},
		Now:      func() time.Time { return w.now },
		Rand:     rand.Reader,
		Platform: w.platform,
	})
	return nil
}

// running returns the lock, launching Kleia the first time.
func (w *lockPassphraseWorld) running(ctx context.Context) (ports.Lock, error) {
	if w.lock == nil {
		if err := w.start(ctx); err != nil {
			return nil, err
		}
	}
	return w.lock, nil
}

// must plays a step of the scenery, which must be accepted.
func (w *lockPassphraseWorld) must(ctx context.Context, what string, do func(ports.Lock) error) error {
	l, err := w.running(ctx)
	if err != nil {
		return err
	}
	if err := do(l); err != nil {
		return fmt.Errorf("the owner %s: %w", what, err)
	}
	return nil
}

// act plays the action of the scenario: the keychain is read first, the
// outcome is kept for the Then steps.
func (w *lockPassphraseWorld) act(ctx context.Context, do func(ports.Lock) error) error {
	l, err := w.running(ctx)
	if err != nil {
		return err
	}
	w.before = map[ports.SecretRef]lockHeld{}
	for _, ref := range lockRefs {
		w.before[ref] = w.held(ctx, ref)
	}
	w.err = do(l)
	return nil
}

func (w *lockPassphraseWorld) held(ctx context.Context, ref ports.SecretRef) lockHeld {
	v, err := w.keychain.Get(ctx, ref)
	return lockHeld{value: v, found: err == nil}
}

// typeWrong types a wrong passphrase n times, the clock moved past the
// longest delay between two attempts, and keeps the time of the last one.
func (w *lockPassphraseWorld) typeWrong(ctx context.Context, n int) error {
	l, err := w.running(ctx)
	if err != nil {
		return err
	}
	for i := range n {
		if i > 0 {
			w.now = w.now.Add(time.Minute)
		}
		err := l.Unlock(ctx, ports.LockCredentials{Passphrase: lockWrongPassphrase})
		if coded, ok := errcode.As(err); !ok || coded.Code != "lock.passphrase_wrong" {
			return fmt.Errorf("wrong passphrase %d of %d: %s, expected lock.passphrase_wrong", i+1, n, lockOutcome(err))
		}
		w.lastFailure = w.now
	}
	return nil
}

// lockOutcome describes the outcome of a call for a failure message.
func lockOutcome(err error) string {
	if err == nil {
		return "accepted"
	}
	return err.Error()
}

// afterFailure moves the clock to the delay after the last failure.
func (w *lockPassphraseWorld) afterFailure(after string) error {
	d, err := time.ParseDuration(after)
	if err != nil {
		return err
	}
	w.now = w.lastFailure.Add(d)
	return nil
}

// refused checks the action failed with the code, and returns it.
func (w *lockPassphraseWorld) refused(code string) (*errcode.Error, error) {
	if w.err == nil {
		return nil, fmt.Errorf("kleia accepted it, expected the code %q", code)
	}
	coded, ok := errcode.As(w.err)
	if !ok {
		return nil, fmt.Errorf("kleia refused it without a code: %s", w.err.Error())
	}
	if coded.Code != errcode.Code(code) {
		return nil, fmt.Errorf("kleia refused it with %q, expected %q", coded.Error(), code)
	}
	return coded, nil
}

// savedSettings reads the settings file as a new launch reads it.
func (w *lockPassphraseWorld) savedSettings(ctx context.Context) (ports.Settings, error) {
	return yamlconfig.New(w.settingsPath()).Load(ctx)
}

// lockVerifierOf is the verifier the lock stores for a passphrase, made by a
// lock of the domain over a keychain of its own.
func lockVerifierOf(ctx context.Context, passphrase string) (string, error) {
	k := keychaintest.New()
	l := lock.New(lock.Deps{
		Keychain:     k,
		Declined:     func() bool { return false },
		SaveDeclined: func(bool) error { return nil },
		Now:          func() time.Time { return lockClock },
		Rand:         rand.Reader,
	})
	if err := l.SetPassphrase(ctx, passphrase); err != nil {
		return "", err
	}
	return k.Get(ctx, "lock/passphrase")
}

func initLockPassphrase(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		dir, err := os.MkdirTemp("", "kleia-lock-")
		lockp = &lockPassphraseWorld{dir: dir, keychain: keychaintest.New(), now: lockClock}
		return ctx, err
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		return ctx, errors.Join(err, os.RemoveAll(lockp.dir))
	})
	initLockPassphraseGiven(sc)
	initLockPassphraseWhen(sc)
	initLockPassphraseThen(sc)
}

func initLockPassphraseGiven(sc *godog.ScenarioContext) {
	step(sc, `^Kleia starts for the first time$`, func(ctx context.Context) error {
		l, err := lockp.running(ctx)
		if err != nil {
			return err
		}
		if got := l.State().Decision; got != ports.LockUndecided {
			return fmt.Errorf("a first launch is %q, expected undecided", got)
		}
		return nil
	})
	step(sc, `^the owner has declined the lock$`, func(ctx context.Context) error {
		return lockp.must(ctx, "declines the lock", func(l ports.Lock) error { return l.Decline(ctx) })
	})
	step(sc, `^the owner has set the passphrase "([^"]*)"$`, func(ctx context.Context, passphrase string) error {
		return lockp.must(ctx, "sets the passphrase", func(l ports.Lock) error { return l.SetPassphrase(ctx, passphrase) })
	})
	step(sc, `^the owner has set the passphrase "([^"]*)" and unlocked Kleia$`, func(ctx context.Context, passphrase string) error {
		return lockp.must(ctx, "sets the passphrase and unlocks", func(l ports.Lock) error {
			if err := l.SetPassphrase(ctx, passphrase); err != nil {
				return err
			}
			return l.Unlock(ctx, ports.LockCredentials{Passphrase: passphrase})
		})
	})
	step(sc, `^the owner has typed a wrong passphrase (\d+) times?, each once the delay was over$`,
		func(ctx context.Context, n int) error { return lockp.typeWrong(ctx, n) })
	step(sc, `^the owner has unlocked Kleia with "([^"]*)" (\S+) after the last failure$`,
		func(ctx context.Context, passphrase, after string) error {
			if err := lockp.afterFailure(after); err != nil {
				return err
			}
			return lockp.must(ctx, "unlocks", func(l ports.Lock) error {
				return l.Unlock(ctx, ports.LockCredentials{Passphrase: passphrase})
			})
		})
	step(sc, `^the owner has locked Kleia$`, func(ctx context.Context) error {
		return lockp.must(ctx, "locks Kleia", func(l ports.Lock) error { return l.LockNow(ctx) })
	})
	step(sc, `^Kleia has been relaunched$`, func(ctx context.Context) error { return lockp.start(ctx) })
	step(sc, `^the system keychain stops answering$`, func() {
		lockp.keychain.Fail(errors.New("org.freedesktop.secrets not found"))
	})

	step(sc, `^the settings file is left as it was$`, func() {})
	step(sc, `^the settings file has been deleted$`, func() error {
		for _, path := range []string{lockp.settingsPath(), lockp.settingsPath() + ".approved"} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return nil
	})
	step(sc, `^the settings file remembers a decline$`, func(ctx context.Context) error {
		store := yamlconfig.New(lockp.settingsPath())
		s, err := store.Load(ctx)
		if err != nil {
			return err
		}
		s.Lock.Declined = true
		return store.Save(s)
	})

	step(sc, `^the environment variable "([^"]+)" holds the verifier of "([^"]*)"$`,
		func(ctx context.Context, name, passphrase string) error {
			verifier, err := lockVerifierOf(ctx, passphrase)
			if err != nil {
				return fmt.Errorf("making the verifier: %w", err)
			}
			return cfg.setenv(name, &verifier)
		})
}

func initLockPassphraseWhen(sc *godog.ScenarioContext) {
	step(sc, `^Kleia is relaunched$`, func(ctx context.Context) error { return lockp.start(ctx) })
	step(sc, `^Kleia starts on the system keychain$`, func(ctx context.Context) error {
		lockp.system = keyring.NewKeychain()
		return lockp.start(ctx)
	})
	step(sc, `^the owner declines the lock$`, func(ctx context.Context) error {
		return lockp.act(ctx, func(l ports.Lock) error { return l.Decline(ctx) })
	})
	step(sc, `^the owner sets the passphrase "([^"]*)"$`, func(ctx context.Context, passphrase string) error {
		return lockp.act(ctx, func(l ports.Lock) error { return l.SetPassphrase(ctx, passphrase) })
	})
	step(sc, `^the owner unlocks with "([^"]*)"$`, func(ctx context.Context, passphrase string) error {
		return lockp.act(ctx, func(l ports.Lock) error {
			return l.Unlock(ctx, ports.LockCredentials{Passphrase: passphrase})
		})
	})
	step(sc, `^the owner unlocks with "([^"]*)" (\S+) after the last failure$`,
		func(ctx context.Context, passphrase, after string) error {
			if err := lockp.afterFailure(after); err != nil {
				return err
			}
			return lockp.act(ctx, func(l ports.Lock) error {
				return l.Unlock(ctx, ports.LockCredentials{Passphrase: passphrase})
			})
		})
	step(sc, `^the owner disables the lock with "([^"]*)"$`, func(ctx context.Context, passphrase string) error {
		return lockp.act(ctx, func(l ports.Lock) error {
			return l.Disable(ctx, ports.LockCredentials{Passphrase: passphrase})
		})
	})
}

func initLockPassphraseThen(sc *godog.ScenarioContext) {
	step(sc, `^Kleia accepts it$`, func() error {
		if lockp.err != nil {
			return fmt.Errorf("kleia refused it: %s", lockp.err.Error())
		}
		return nil
	})
	step(sc, `^Kleia refuses it with the code "([^"]+)"$`, func(code string) error {
		_, err := lockp.refused(code)
		return err
	})
	step(sc, `^Kleia refuses it with the code "([^"]+)" and the parameter "([^"]+)" = "([^"]*)"$`,
		func(code, key, value string) error {
			coded, err := lockp.refused(code)
			if err != nil {
				return err
			}
			if got := coded.Params[key]; got != value {
				return fmt.Errorf("parameter %q is %q, expected %q (%s)", key, got, value, coded.Error())
			}
			return nil
		})
	step(sc, `^Kleia is (undecided|open|locked|unlocked)$`, func(ctx context.Context, decision string) error {
		l, err := lockp.running(ctx)
		if err != nil {
			return err
		}
		if got := l.State().Decision; got != ports.LockDecision(decision) {
			return fmt.Errorf("kleia is %q, expected %q", got, decision)
		}
		return nil
	})
	step(sc, `^the settings file remembers the decline$`, func(ctx context.Context) error {
		s, err := lockp.savedSettings(ctx)
		if err != nil {
			return err
		}
		if !s.Lock.Declined {
			return errors.New("the settings file does not remember the decline")
		}
		return nil
	})
	step(sc, `^the keychain holds under "([^"]+)" an Argon2id verifier, never the passphrase itself$`,
		func(ctx context.Context, ref string) error {
			return expectArgon2idVerifier(lockp.held(ctx, ports.SecretRef(ref)), lockPassphrase)
		})
	step(sc, `^the keychain holds nothing under "([^"]+)"$`, func(ctx context.Context, ref string) error {
		_, err := lockp.keychain.Get(ctx, ports.SecretRef(ref))
		if !errors.Is(err, ports.ErrSecretNotFound) {
			return fmt.Errorf("the keychain still answers for %s (%s)", ref, lockOutcome(err))
		}
		return nil
	})
	step(sc, `^the keychain still holds what it held under "([^"]+)"$`, func(ctx context.Context, ref string) error {
		before, after := lockp.before[ports.SecretRef(ref)], lockp.held(ctx, ports.SecretRef(ref))
		if before != after {
			return fmt.Errorf("%s changed: held %v before, %v after", ref, before.found, after.found)
		}
		return nil
	})
}

// expectArgon2idVerifier checks the value is a PHC string of the ADR's
// parameters, with a 16-byte salt and a 32-byte output, and does not hold
// the passphrase.
func expectArgon2idVerifier(held lockHeld, passphrase string) error {
	if !held.found {
		return errors.New("the keychain holds no verifier")
	}
	if strings.Contains(held.value, passphrase) {
		return errors.New("the keychain holds the passphrase itself")
	}
	rest, ok := strings.CutPrefix(held.value, lockArgon2idPrefix)
	if !ok {
		return fmt.Errorf("the verifier does not start with %q", lockArgon2idPrefix)
	}
	salt, hash, ok := strings.Cut(rest, "$")
	if !ok {
		return errors.New("the verifier has no salt and hash")
	}
	for _, part := range []struct {
		name string
		b64  string
		size int
	}{{"salt", salt, 16}, {"hash", hash, 32}} {
		raw, err := base64.RawStdEncoding.DecodeString(part.b64)
		if err != nil {
			return fmt.Errorf("the %s is not unpadded base64: %s", part.name, err.Error())
		}
		if len(raw) != part.size {
			return fmt.Errorf("the %s is %d bytes, expected %d", part.name, len(raw), part.size)
		}
	}
	return nil
}
