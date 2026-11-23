package acceptance_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/ports"
)

// Steps of the TOTP second factor (E21-3, ADR "local unlock"), over the world
// of lock_passphrase_steps_test.go: the lock of the domain, the keychain
// double and the clock fixed by the scenario. The authenticator app is played
// by totpCode, an RFC 6238 generator of the test, from the secret BeginTOTP
// returned.

// totpPeriod is the step of the codes the ADR fixes.
const totpPeriod = 30 * time.Second

// totpSecretEncoding is base32 without padding, as an authenticator app
// reads the secret.
var totpSecretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// recoveryCodeForm is a recovery code as Kleia shows it: two groups of five
// Crockford base32 characters (no I, L, O, U).
var recoveryCodeForm = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{5}-[0-9A-HJKMNP-TV-Z]{5}$`)

// lockPassphraseArg matches a passphrase argument: quoted, or "no passphrase".
const lockPassphraseArg = `(no passphrase|"[^"]*")`

// lockFactorRecord is the JSON record the lock keeps under "lock/factor".
type lockFactorRecord struct {
	Method   string   `json:"method"`
	Secret   string   `json:"secret"`
	Recovery []string `json:"recovery"`
}

type lockTOTPWorld struct {
	// app is the secret of the enrolled authenticator app.
	app string
	// enrollment is what the last BeginTOTP returned; its secret is the app
	// being enrolled.
	enrollment ports.TOTPEnrollment
	// recovery are the codes shown at the last confirmed enrollment.
	recovery []string
	// usedRecovery are the recovery codes accepted since.
	usedRecovery []string
	// lastCode is the last authenticator code Kleia accepted.
	lastCode string
	// pendingCode is the authenticator code of the call in progress.
	pendingCode string
}

var lockt *lockTOTPWorld

// totpCode is the RFC 6238 code (HMAC-SHA1, 6 digits, 30 s) of the secret at
// the time, as an authenticator app computes it.
func totpCode(secret string, at time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("no authenticator app holds a secret")
	}
	key, err := totpSecretEncoding.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", fmt.Errorf("the secret is not unpadded base32: %s", err.Error())
	}
	mac := hmac.New(sha1.New, key)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(at.Unix()/int64(totpPeriod/time.Second))))
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", bin%1_000_000), nil
}

// wrongTOTPCode is a 6-digit code that no step of the accepted window gives.
func wrongTOTPCode(secret string, at time.Time) (string, error) {
	valid := map[string]bool{}
	for _, skew := range []time.Duration{-totpPeriod, 0, totpPeriod} {
		code, err := totpCode(secret, at.Add(skew))
		if err != nil {
			return "", err
		}
		valid[code] = true
	}
	var n int
	for {
		n = (n + 1) % 1_000_000
		if code := fmt.Sprintf("%06d", n); !valid[code] {
			return code, nil
		}
	}
}

// passphraseArg reads a passphrase argument.
func passphraseArg(arg string) string {
	if arg == "no passphrase" {
		return ""
	}
	return strings.Trim(arg, `"`)
}

// answer is the owner's answer for the second factor, at the current time.
func (w *lockTOTPWorld) answer(factor string) (ports.FactorAnswer, error) {
	w.pendingCode = ""
	firstRecovery := func() (string, error) {
		if len(w.recovery) == 0 {
			return "", errors.New("no recovery code was shown")
		}
		return w.recovery[0], nil
	}
	switch factor {
	case "no second factor":
		return ports.FactorAnswer{}, nil
	case "the code the authenticator app shows":
		code, err := totpCode(w.app, lockp.now)
		w.pendingCode = code
		return ports.FactorAnswer{Kind: ports.FactorTOTP, Code: code}, err
	case "a wrong authenticator code":
		code, err := wrongTOTPCode(w.app, lockp.now)
		return ports.FactorAnswer{Kind: ports.FactorTOTP, Code: code}, err
	case "the authenticator code used last":
		if w.lastCode == "" {
			return ports.FactorAnswer{}, errors.New("no authenticator code was accepted yet")
		}
		return ports.FactorAnswer{Kind: ports.FactorTOTP, Code: w.lastCode}, nil
	case "the first recovery code":
		code, err := firstRecovery()
		return ports.FactorAnswer{Kind: ports.FactorRecovery, Code: code}, err
	case "the first recovery code typed in lowercase with a space for the dash":
		code, err := firstRecovery()
		return ports.FactorAnswer{Kind: ports.FactorRecovery, Code: strings.ToLower(strings.Replace(code, "-", " ", 1))}, err
	}
	if answer, ok := platformAnswer(factor); ok {
		return answer, nil
	}
	return ports.FactorAnswer{}, fmt.Errorf("unknown second-factor answer %q", factor)
}

// accepted records what a call Kleia accepted consumed.
func (w *lockTOTPWorld) accepted(answer ports.FactorAnswer) {
	switch answer.Kind {
	case ports.FactorTOTP:
		if w.pendingCode != "" {
			w.lastCode = w.pendingCode
		}
	case ports.FactorRecovery:
		w.usedRecovery = append(w.usedRecovery, w.recovery[0])
	case ports.FactorAbsent, ports.FactorPlatform:
		// nothing consumed
	}
}

// credentials moves the clock by later and returns the credentials typed.
func (w *lockTOTPWorld) credentials(later, passphrase, factor string) (ports.LockCredentials, error) {
	if later != "" {
		d, err := time.ParseDuration(later)
		if err != nil {
			return ports.LockCredentials{}, err
		}
		lockp.now = lockp.now.Add(d)
	}
	answer, err := w.answer(factor)
	return ports.LockCredentials{Passphrase: passphraseArg(passphrase), Factor: answer}, err
}

// confirm confirms the pending enrollment with the code the app being
// enrolled shows, and keeps what Kleia returned.
func (w *lockTOTPWorld) confirm(ctx context.Context, l ports.Lock) error {
	code, err := totpCode(w.enrollment.Secret, lockp.now)
	if err != nil {
		return err
	}
	codes, err := l.ConfirmTOTP(ctx, code)
	if err != nil {
		return err
	}
	w.app, w.recovery, w.usedRecovery, w.lastCode = w.enrollment.Secret, codes, nil, code
	return nil
}

// factorRecord reads the record the keychain holds under ref.
func factorRecord(ctx context.Context, ref string) (lockFactorRecord, error) {
	held := lockp.held(ctx, ports.SecretRef(ref))
	if !held.found {
		return lockFactorRecord{}, fmt.Errorf("the keychain holds nothing under %s", ref)
	}
	var record lockFactorRecord
	if err := json.Unmarshal([]byte(held.value), &record); err != nil {
		return lockFactorRecord{}, fmt.Errorf("%s is not a JSON record: %s", ref, err.Error())
	}
	return record, nil
}

func initLockTOTP(sc *godog.ScenarioContext) {
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		lockt = &lockTOTPWorld{}
		return ctx, nil
	})
	initLockTOTPGiven(sc)
	initLockTOTPWhen(sc)
	initLockTOTPThen(sc)
}

func initLockTOTPGiven(sc *godog.ScenarioContext) {
	step(sc, `^the owner, whose passphrase is "([^"]*)", has enrolled an authenticator app$`,
		func(ctx context.Context, passphrase string) error {
			return lockp.must(ctx, "enrolls an authenticator app", func(l ports.Lock) error {
				if err := l.SetPassphrase(ctx, passphrase); err != nil {
					return err
				}
				creds := ports.LockCredentials{Passphrase: passphrase}
				if err := l.Unlock(ctx, creds); err != nil {
					return err
				}
				enrollment, err := l.BeginTOTP(ctx, creds)
				if err != nil {
					return err
				}
				lockt.enrollment = enrollment
				return lockt.confirm(ctx, l)
			})
		})
	step(sc, `^the owner has begun enrolling (?:an|a new) authenticator app(?: (\S+) later)? with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.must(ctx, "begins enrolling an authenticator app", func(l ports.Lock) error {
				enrollment, err := l.BeginTOTP(ctx, creds)
				if err != nil {
					return err
				}
				lockt.enrollment = enrollment
				lockt.accepted(creds.Factor)
				return nil
			})
		})
	step(sc, `^the owner has unlocked Kleia (\S+) later with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.must(ctx, "unlocks", func(l ports.Lock) error {
				if err := l.Unlock(ctx, creds); err != nil {
					return err
				}
				lockt.accepted(creds.Factor)
				return nil
			})
		})
}

func initLockTOTPWhen(sc *godog.ScenarioContext) {
	step(sc, `^the owner confirms the enrollment with the code the (?:new )?authenticator app shows$`,
		func(ctx context.Context) error {
			return lockp.act(ctx, func(l ports.Lock) error { return lockt.confirm(ctx, l) })
		})
	step(sc, `^the owner unlocks (\S+) later with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.act(ctx, func(l ports.Lock) error { return l.Unlock(ctx, creds) })
		})
	step(sc, `^the owner begins enrolling a new authenticator app (\S+) later with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.act(ctx, func(l ports.Lock) error {
				enrollment, err := l.BeginTOTP(ctx, creds)
				if err == nil {
					lockt.enrollment = enrollment
				}
				return err
			})
		})
	step(sc, `^the owner switches the second factor off (\S+) later with `+lockPassphraseArg+` and (.+)$`,
		func(ctx context.Context, later, passphrase, factor string) error {
			creds, err := lockt.credentials(later, passphrase, factor)
			if err != nil {
				return err
			}
			return lockp.act(ctx, func(l ports.Lock) error { return l.ClearFactor(ctx, creds) })
		})
}

func initLockTOTPThen(sc *godog.ScenarioContext) {
	step(sc, `^the authenticator app received a (\d+)-byte secret in unpadded base32 and the URI "([^"]+)"$`,
		func(size int, uri string) error { return expectTOTPEnrollment(lockt.enrollment, size, uri) })
	step(sc, `^Kleia shows ten different recovery codes written XXXXX-XXXXX in Crockford base32$`, func() error {
		if len(lockt.recovery) != 10 {
			return fmt.Errorf("kleia shows %d recovery codes, expected 10", len(lockt.recovery))
		}
		seen := map[string]bool{}
		for _, code := range lockt.recovery {
			if !recoveryCodeForm.MatchString(code) {
				return fmt.Errorf("the recovery code %q is not written XXXXX-XXXXX in Crockford base32", code)
			}
			if seen[code] {
				return fmt.Errorf("the recovery code %q is shown twice", code)
			}
			seen[code] = true
		}
		return nil
	})
	step(sc, `^the second factor is "(none|totp|platform)"$`, func(ctx context.Context, factor string) error {
		l, err := lockp.running(ctx)
		if err != nil {
			return err
		}
		if got := l.State().Factor; got != ports.LockFactor(factor) {
			return fmt.Errorf("the second factor is %q, expected %q", got, factor)
		}
		return nil
	})
	step(sc, `^the keychain held nothing under "([^"]+)" before the confirmation$`, func(ref string) error {
		if held := lockp.before[ports.SecretRef(ref)]; held.found {
			return fmt.Errorf("the keychain already held %s before the confirmation", ref)
		}
		return nil
	})
	step(sc, `^the keychain holds under "([^"]+)" the secret of the authenticator app and the SHA-256 hashes of (\d+) unused recovery codes, never the codes themselves$`,
		func(ctx context.Context, ref string, unused int) error {
			record, err := factorRecord(ctx, ref)
			if err != nil {
				return err
			}
			raw := lockp.held(ctx, ports.SecretRef(ref)).value
			for _, code := range lockt.recovery {
				if strings.Contains(raw, code) || strings.Contains(raw, strings.ReplaceAll(code, "-", "")) {
					return fmt.Errorf("the keychain holds the recovery code %q itself", code)
				}
			}
			return expectTOTPRecord(record, unused)
		})
	step(sc, `^the next attempt is delayed by (\S+)$`, func(ctx context.Context, delay string) error {
		d, err := time.ParseDuration(delay)
		if err != nil {
			return err
		}
		held := lockp.held(ctx, "lock/attempts")
		if !held.found {
			return errors.New("the keychain records no failed attempt under lock/attempts")
		}
		_, notBefore, ok := strings.Cut(held.value, ":")
		ms, err := strconv.ParseInt(notBefore, 10, 64)
		if !ok || err != nil {
			return fmt.Errorf("lock/attempts holds %q, expected <failures>:<not_before_unix_ms>", held.value)
		}
		if want := lockp.now.Add(d).UnixMilli(); ms != want {
			return fmt.Errorf("the next attempt is allowed %dms from now, expected %dms", ms-lockp.now.UnixMilli(), d.Milliseconds())
		}
		return nil
	})
}

// expectTOTPEnrollment checks the secret given to the app and its URI, the
// placeholder <secret> of the expected URI standing for that secret.
func expectTOTPEnrollment(enrollment ports.TOTPEnrollment, size int, uri string) error {
	if strings.Contains(enrollment.Secret, "=") {
		return fmt.Errorf("the secret %q is padded", enrollment.Secret)
	}
	key, err := totpSecretEncoding.DecodeString(enrollment.Secret)
	if err != nil {
		return fmt.Errorf("the secret %q is not base32: %s", enrollment.Secret, err.Error())
	}
	if len(key) != size {
		return fmt.Errorf("the secret is %d bytes, expected %d", len(key), size)
	}
	got, err := url.Parse(enrollment.URI)
	if err != nil {
		return fmt.Errorf("the URI %q does not parse: %s", enrollment.URI, err.Error())
	}
	want, err := url.Parse(strings.ReplaceAll(uri, "<secret>", enrollment.Secret))
	if err != nil {
		return err
	}
	if got.Scheme != want.Scheme || got.Host != want.Host || got.Path != want.Path ||
		!maps.EqualFunc(got.Query(), want.Query(), slices.Equal) {
		return fmt.Errorf("the URI is %q, expected %q", enrollment.URI, want.String())
	}
	return nil
}

// expectTOTPRecord checks the factor record holds the enrolled app's secret
// and, as lowercase hex SHA-256, exactly the unused recovery codes: whatever
// canonical form of a code is hashed, the stored hashes are those of the
// codes shown and not yet used, and no code is stored in clear.
func expectTOTPRecord(record lockFactorRecord, unused int) error {
	if record.Method != "totp" {
		return fmt.Errorf("the record's method is %q, expected totp", record.Method)
	}
	if record.Secret != lockt.app {
		return fmt.Errorf("the record holds the secret %q, expected the enrolled app's %q", record.Secret, lockt.app)
	}
	if len(record.Recovery) != unused {
		return fmt.Errorf("the record holds %d recovery hashes, expected %d", len(record.Recovery), unused)
	}
	for _, hash := range record.Recovery {
		if len(hash) != sha256.Size*2 || strings.ToLower(hash) != hash {
			return fmt.Errorf("the recovery entry %q is not a lowercase hex SHA-256", hash)
		}
	}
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
		got := slices.Clone(record.Recovery)
		slices.Sort(got)
		slices.Sort(want)
		if slices.Equal(got, want) {
			return nil
		}
	}
	return fmt.Errorf("the record's recovery hashes are not the SHA-256 of the %d unused codes shown", unused)
}
