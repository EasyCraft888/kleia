package acceptance_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/platformauthtest"
)

// Steps of the platform authenticator (E21-4, ADR "local unlock"), over the
// worlds of lock_passphrase_steps_test.go and lock_totp_steps_test.go: the
// lock of the domain, the keychain double and the clock fixed by the
// scenario. The operating system's authenticator is platformauthtest, a
// scripted double that never prompts anyone: it offers the method and the
// finger set the scenario sets, answers each prompt with the next scripted
// result, and records the reason of every prompt.

// lockPlatformUnlockReason is the localized reason the window passes for an
// unlock prompt.
const lockPlatformUnlockReason = "Unlock Kleia"

// lockPlatformRecord is the JSON record the lock keeps under "lock/factor"
// for the platform factor; DomainState is the finger set the prompt was
// answered with, as the port returned it.
type lockPlatformRecord struct {
	Method      string   `json:"method"`
	DomainState []byte   `json:"domain_state"`
	Recovery    []string `json:"recovery"`
}

type lockPlatformWorld struct {
	// os is the authenticator of this machine.
	os *platformauthtest.Fake
	// shown is how many prompts the operating system had shown when the
	// action of the scenario started.
	shown int
}

var lockpf *lockPlatformWorld

// script queues the owner's answer to the next prompt.
func (w *lockPlatformWorld) script(result error) {
	w.os.Results = append(w.os.Results, result)
}

// platformAnswer is the owner's answer for the platform factor, scripted on
// the double; ok is false when factor is not a platform answer.
func platformAnswer(factor string) (ports.FactorAnswer, bool) {
	switch factor {
	case "a confirmed platform prompt":
		lockpf.script(nil)
	case "a cancelled platform prompt":
		lockpf.script(ports.ErrPlatformDeclined)
	default:
		return ports.FactorAnswer{}, false
	}
	return ports.FactorAnswer{Kind: ports.FactorPlatform, Reason: lockPlatformUnlockReason}, true
}

// confirmPlatform confirms the pending platform enrollment at a prompt the
// owner confirms, and keeps the recovery codes Kleia returned.
func (w *lockPlatformWorld) confirmPlatform(ctx context.Context, l ports.Lock, reason string) error {
	w.script(nil)
	codes, err := l.ConfirmPlatform(ctx, reason)
	if err != nil {
		return err
	}
	lockt.app, lockt.recovery, lockt.usedRecovery, lockt.lastCode = "", codes, nil, ""
	return nil
}

func initLockPlatform(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lockpf = &lockPlatformWorld{os: &platformauthtest.Fake{Offered: ports.PlatformNone}}
		lockp.platform = lockpf.os
		return ctx, nil
	})
	sc.StepContext().Before(func(ctx context.Context, st *godog.Step) (context.Context, error) {
		if st.Type == "Action" {
			lockpf.shown = len(lockpf.os.Reasons())
		}
		return ctx, nil
	})
	initLockPlatformGiven(sc)
	initLockPlatformWhen(sc)
	initLockPlatformThen(sc)
}

func initLockPlatformGiven(sc *godog.ScenarioContext) {
	step(sc, `^this machine offers no platform authenticator$`, func() {
		lockpf.os.Offered, lockpf.os.FingerSet = ports.PlatformNone, nil
	})
	step(sc, `^this machine offers Touch ID with the fingers "([^"]+)" enrolled$`, func(fingers string) {
		lockpf.os.Offered, lockpf.os.FingerSet = ports.PlatformTouchID, []byte(fingers)
	})
	step(sc, `^this machine no longer offers a platform authenticator$`, func() {
		lockpf.os.Offered, lockpf.os.FingerSet = ports.PlatformNone, nil
	})
	step(sc, `^the fingers enrolled in Touch ID have changed to "([^"]+)"$`, func(fingers string) {
		lockpf.os.FingerSet = []byte(fingers)
	})
	step(sc, `^the owner, whose passphrase is "([^"]*)", has enrolled the platform authenticator$`,
		func(ctx context.Context, passphrase string) error {
			return lockp.must(ctx, "enrolls the platform authenticator", func(l ports.Lock) error {
				if err := l.SetPassphrase(ctx, passphrase); err != nil {
					return err
				}
				creds := ports.LockCredentials{Passphrase: passphrase}
				if err := l.Unlock(ctx, creds); err != nil {
					return err
				}
				if err := l.BeginPlatform(ctx, creds); err != nil {
					return err
				}
				return lockpf.confirmPlatform(ctx, l, "Use Touch ID to enroll it in Kleia")
			})
		})
	step(sc, `^the owner has begun enrolling the platform authenticator(?: (\S+) later)? with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.must(ctx, "begins enrolling the platform authenticator", func(l ports.Lock) error {
				if err := l.BeginPlatform(ctx, creds); err != nil {
					return err
				}
				lockt.accepted(creds.Factor)
				return nil
			})
		})
}

func initLockPlatformWhen(sc *godog.ScenarioContext) {
	step(sc, `^the owner begins enrolling the platform authenticator(?: (\S+) later)? with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.act(ctx, func(l ports.Lock) error { return l.BeginPlatform(ctx, creds) })
		})
	step(sc, `^the owner confirms the platform enrollment at the prompt "([^"]*)"$`,
		func(ctx context.Context, reason string) error {
			return lockp.act(ctx, func(l ports.Lock) error { return lockpf.confirmPlatform(ctx, l, reason) })
		})
}

func initLockPlatformThen(sc *godog.ScenarioContext) {
	step(sc, `^Kleia refuses it with the code "([^"]+)" for the method "([^"]+)" on the operating system Kleia runs on$`,
		func(code, method string) error {
			coded, err := lockp.refused(code)
			if err != nil {
				return err
			}
			want := map[string]string{"method": method, "os": runtime.GOOS}
			for key, value := range want {
				if got := coded.Params[key]; got != value {
					return fmt.Errorf("parameter %q is %q, expected %q (%s)", key, got, value, coded.Error())
				}
			}
			return nil
		})
	step(sc, `^Kleia reports the platform authenticator "(none|touch_id|windows_hello)"$`,
		func(ctx context.Context, method string) error {
			l, err := lockp.running(ctx)
			if err != nil {
				return err
			}
			if got := l.State().Platform; got != ports.PlatformMethod(method) {
				return fmt.Errorf("kleia reports the platform authenticator %q, expected %q", got, method)
			}
			return nil
		})
	step(sc, `^the operating system showed no prompt$`, func() error {
		if shown := lockpf.os.Reasons()[lockpf.shown:]; len(shown) != 0 {
			return fmt.Errorf("the operating system showed %d prompts (%q), expected none", len(shown), shown)
		}
		return nil
	})
	step(sc, `^the operating system showed one prompt, with the reason "([^"]*)"$`, func(reason string) error {
		shown := lockpf.os.Reasons()[lockpf.shown:]
		if len(shown) != 1 || shown[0] != reason {
			return fmt.Errorf("the operating system showed the prompts %q, expected one with the reason %q", shown, reason)
		}
		return nil
	})
	step(sc, `^the keychain holds under "([^"]+)" the platform factor bound to the fingers "([^"]+)" and the SHA-256 hashes of (\d+) unused recovery codes, with no secret$`,
		func(ctx context.Context, ref, fingers string, unused int) error {
			held := lockp.held(ctx, ports.SecretRef(ref))
			if !held.found {
				return fmt.Errorf("the keychain holds nothing under %s", ref)
			}
			return expectPlatformRecord(held.value, []byte(fingers), unused)
		})
}

// expectPlatformRecord checks the factor record is the platform factor bound
// to the finger set, holds no secret and, as lowercase hex SHA-256, exactly
// the unused recovery codes, none in clear.
func expectPlatformRecord(raw string, fingers []byte, unused int) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return fmt.Errorf("the factor record is not a JSON object: %s", err.Error())
	}
	if secret, ok := fields["secret"]; ok && string(secret) != `""` && string(secret) != "null" {
		return fmt.Errorf("the platform factor record holds a secret: %s", secret)
	}
	var record lockPlatformRecord
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		return fmt.Errorf("the factor record does not parse: %s", err.Error())
	}
	if record.Method != string(ports.LockFactorPlatform) {
		return fmt.Errorf("the record's method is %q, expected platform", record.Method)
	}
	if !bytes.Equal(record.DomainState, fingers) {
		return fmt.Errorf("the record is bound to the fingers %q, expected %q", record.DomainState, fingers)
	}
	for _, code := range lockt.recovery {
		if strings.Contains(raw, code) || strings.Contains(raw, strings.ReplaceAll(code, "-", "")) {
			return fmt.Errorf("the keychain holds the recovery code %q itself", code)
		}
	}
	return expectRecoveryHashes(record.Recovery, unused)
}

// expectRecoveryHashes checks the hashes are the lowercase hex SHA-256 of
// the recovery codes shown and not yet used, whatever canonical form of a
// code is hashed.
func expectRecoveryHashes(hashes []string, unused int) error {
	if len(hashes) != unused {
		return fmt.Errorf("the record holds %d recovery hashes, expected %d", len(hashes), unused)
	}
	got := slices.Sorted(slices.Values(hashes))
	forms := []func(string) string{
		func(c string) string { return strings.ReplaceAll(c, "-", "") },
		func(c string) string { return strings.ToLower(strings.ReplaceAll(c, "-", "")) },
		func(c string) string { return c },
	}
	for _, form := range forms {
		want := []string{}
		for _, code := range lockt.recovery {
			if !slices.Contains(lockt.usedRecovery, code) {
				sum := sha256.Sum256([]byte(form(code)))
				want = append(want, hex.EncodeToString(sum[:]))
			}
		}
		slices.Sort(want)
		if slices.Equal(got, want) {
			return nil
		}
	}
	return errors.New("the record's recovery hashes are not the SHA-256 of the unused codes shown")
}
