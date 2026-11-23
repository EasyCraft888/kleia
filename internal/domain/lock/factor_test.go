package lock

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// codeAt is the code an authenticator app shows for secret at t.
func codeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	key, err := totpEncoding.DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return hotp(key, totpStep(at))
}

func totp(p, code string) ports.LockCredentials {
	return ports.LockCredentials{Passphrase: p, Factor: ports.FactorAnswer{Kind: ports.FactorTOTP, Code: code}}
}

func recovery(p, code string) ports.LockCredentials {
	return ports.LockCredentials{Passphrase: p, Factor: ports.FactorAnswer{Kind: ports.FactorRecovery, Code: code}}
}

// enrolled sets the passphrase, unlocks and enrolls TOTP; it returns the
// secret and the recovery codes, the clock moved past the enrollment's step.
func enrolled(t *testing.T) (*fixture, string, []string) {
	t.Helper()
	ctx := context.Background()
	f := newFixture(t)
	if err := f.l.SetPassphrase(ctx, pass); err != nil {
		t.Fatal(err)
	}
	if err := f.l.Unlock(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	e, err := f.l.BeginTOTP(ctx, creds(pass))
	if err != nil {
		t.Fatal(err)
	}
	codes, err := f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now))
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	return f, e.Secret, codes
}

func (f *fixture) record(t *testing.T) factorRecord {
	t.Helper()
	raw, err := f.k.Get(context.Background(), ports.LockFactorRef)
	if err != nil {
		t.Fatal(err)
	}
	var rec factorRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestTheTOTPTransitions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, err := f.l.BeginTOTP(ctx, creds(pass))
	wantCode(t, err, errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	_, err = f.l.BeginTOTP(ctx, creds(pass))
	wantCode(t, err, errcode.LockLocked)
	_, err = f.l.ConfirmTOTP(ctx, "123456")
	wantCode(t, err, errcode.LockLocked)
	wantCode(t, f.l.ClearFactor(ctx, creds(pass)), errcode.LockLocked)
	_ = f.l.Unlock(ctx, creds(pass))
	_, err = f.l.ConfirmTOTP(ctx, "123456")
	if method := wantParams(t, err, errcode.LockNotEnrolled)["method"]; method != "totp" {
		t.Fatalf("method %s", method)
	}
	if method := wantParams(t, f.l.ClearFactor(ctx, creds(pass)), errcode.LockNotEnrolled)["method"]; method != "none" {
		t.Fatalf("method %s", method)
	}
}

func TestAWrongCodeAtConfirmKeepsTheEnrollmentPending(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.l.Unlock(ctx, creds(pass))
	e, err := f.l.BeginTOTP(ctx, creds(pass))
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.l.ConfirmTOTP(ctx, "not a code")
	wantCode(t, err, errcode.LockFactorWrong)
	if _, err := f.k.Get(ctx, ports.LockAttemptsRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("a wrong confirmation code is not a wrong credential: %v", err)
	}
	codes, err := f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now))
	if err != nil || len(codes) != recoveryCount || f.l.State().Factor != ports.LockFactorTOTP {
		t.Fatalf("confirm: %v %d %s", err, len(codes), f.l.State().Factor)
	}
	_, err = f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now))
	wantCode(t, err, errcode.LockNotEnrolled)
}

func TestThePendingEnrollmentIsDropped(t *testing.T) {
	ctx := context.Background()
	drops := map[string]func(f *fixture, secret string){
		"LockNow": func(f *fixture, _ string) { _ = f.l.LockNow(ctx); _ = f.l.Unlock(ctx, creds(pass)) },
		"a restart": func(f *fixture, _ string) {
			f.start()
			_ = f.l.Unlock(ctx, creds(pass))
		},
		"ChangePassphrase": func(f *fixture, _ string) { _ = f.l.ChangePassphrase(ctx, creds(pass), "short") },
		"ClearFactor":      func(f *fixture, _ string) { _ = f.l.ClearFactor(ctx, creds(pass)) },
		"Disable": func(f *fixture, _ string) {
			_ = f.l.Disable(ctx, creds(pass))
			_ = f.l.SetPassphrase(ctx, pass)
			_ = f.l.Unlock(ctx, creds(pass))
		},
		"a failed BeginTOTP": func(f *fixture, _ string) {
			_, _ = f.l.BeginTOTP(ctx, creds("wrong passphrase"))
			f.now = f.now.Add(time.Minute)
		},
	}
	for name, drop := range drops {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			_ = f.l.SetPassphrase(ctx, pass)
			_ = f.l.Unlock(ctx, creds(pass))
			e, err := f.l.BeginTOTP(ctx, creds(pass))
			if err != nil {
				t.Fatal(err)
			}
			drop(f, e.Secret)
			_, err = f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now))
			wantCode(t, err, errcode.LockNotEnrolled)
		})
	}
}

func TestUnlockWithTheFactor(t *testing.T) {
	ctx := context.Background()
	f, secret, _ := enrolled(t)
	f.start()
	if st := f.l.State(); st.Decision != ports.LockLocked || st.Factor != ports.LockFactorTOTP {
		t.Fatalf("relaunch: %+v", st)
	}
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	other := ports.LockCredentials{Passphrase: pass, Factor: ports.FactorAnswer{Kind: ports.FactorPlatform}}
	wantCode(t, f.l.Unlock(ctx, other), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	code := codeAt(t, secret, f.now)
	if err := f.l.Unlock(ctx, totp(pass, code)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.k.Get(ctx, ports.LockAttemptsRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("a success resets the attempts: %v", err)
	}
	_ = f.l.LockNow(ctx)
	wantCode(t, f.l.Unlock(ctx, totp(pass, code)), errcode.LockFactorWrong)
}

func TestTheLastRecoveryCodeKeepsTheFactor(t *testing.T) {
	ctx := context.Background()
	f, _, codes := enrolled(t)
	for i, code := range codes {
		_ = f.l.LockNow(ctx)
		if err := f.l.Unlock(ctx, recovery(pass, code)); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
		if n := len(f.record(t).Recovery); n != len(codes)-i-1 {
			t.Fatalf("after code %d, %d hashes", i, n)
		}
	}
	if rec := f.record(t); rec.Method != ports.LockFactorTOTP || rec.Recovery == nil || f.l.State().Factor != ports.LockFactorTOTP {
		t.Fatalf("record %+v, state %s", rec, f.l.State().Factor)
	}
	_ = f.l.LockNow(ctx)
	wantCode(t, f.l.Unlock(ctx, recovery(pass, codes[0])), errcode.LockFactorWrong)
}

func TestAFailedRecoveryRewriteRefuses(t *testing.T) {
	ctx := context.Background()
	f, _, codes := enrolled(t)
	_ = f.l.LockNow(ctx)
	f.l.deps.Keychain = failingPut{f.k}
	wantCode(t, f.l.Unlock(ctx, recovery(pass, codes[0])), errcode.SettingsKeychainUnavailable)
	if f.decision() != ports.LockLocked || len(f.record(t).Recovery) != recoveryCount {
		t.Fatalf("decision %s", f.decision())
	}
}

func TestAFailedConfirmWriteRefuses(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.l.Unlock(ctx, creds(pass))
	e, _ := f.l.BeginTOTP(ctx, creds(pass))
	f.l.deps.Keychain = failingPut{f.k}
	_, err := f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now))
	wantCode(t, err, errcode.SettingsKeychainUnavailable)
	if f.l.State().Factor != ports.LockFactorNone {
		t.Fatal("a factor that was not written is enrolled")
	}
}

func TestReEnrollingReplacesTheFactorAtConfirmOnly(t *testing.T) {
	ctx := context.Background()
	f, old, _ := enrolled(t)
	e, err := f.l.BeginTOTP(ctx, totp(pass, codeAt(t, old, f.now)))
	if err != nil {
		t.Fatal(err)
	}
	if f.record(t).Secret != old {
		t.Fatal("begin replaced the factor")
	}
	if _, err := f.l.ConfirmTOTP(ctx, codeAt(t, e.Secret, f.now)); err != nil {
		t.Fatal(err)
	}
	if f.record(t).Secret != e.Secret {
		t.Fatal("confirm kept the old factor")
	}
}

func TestClearFactor(t *testing.T) {
	ctx := context.Background()
	f, secret, _ := enrolled(t)
	wantCode(t, f.l.ClearFactor(ctx, creds(pass)), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	f.l.deps.Keychain = failingDelete{f.k, ports.LockFactorRef}
	wantCode(t, f.l.ClearFactor(ctx, totp(pass, codeAt(t, secret, f.now))), errcode.SettingsKeychainUnavailable)
	f.now = f.now.Add(time.Minute)
	f.l.deps.Keychain = f.k
	if err := f.l.ClearFactor(ctx, totp(pass, codeAt(t, secret, f.now))); err != nil {
		t.Fatal(err)
	}
	if _, err := f.k.Get(ctx, ports.LockFactorRef); !errors.Is(err, ports.ErrSecretNotFound) || f.l.State().Factor != ports.LockFactorNone {
		t.Fatalf("factor kept: %v", err)
	}
	if _, err := f.k.Get(ctx, ports.LockPassphraseRef); err != nil {
		t.Fatalf("passphrase gone: %v", err)
	}
}

func TestTheFactorGuardsChangesAndDisable(t *testing.T) {
	ctx := context.Background()
	f, secret, codes := enrolled(t)
	wantCode(t, f.l.ChangePassphrase(ctx, creds(pass), "another passphrase"), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	wantCode(t, f.l.Disable(ctx, creds(pass)), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	if err := f.l.ChangePassphrase(ctx, recovery(pass, codes[0]), "another passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := f.l.Disable(ctx, totp("another passphrase", codeAt(t, secret, f.now))); err != nil {
		t.Fatal(err)
	}
	if st := f.l.State(); st.Decision != ports.LockOpen || st.Factor != ports.LockFactorNone {
		t.Fatalf("state %+v", st)
	}
}

func TestAnUnreadableFactorRecordRefusesEveryAnswer(t *testing.T) {
	ctx := context.Background()
	f, secret, codes := enrolled(t)
	_ = f.k.Put(ctx, ports.LockFactorRef, "not json")
	f.start()
	if f.l.State().Factor != ports.LockFactorNone {
		t.Fatalf("factor %s", f.l.State().Factor)
	}
	wantCode(t, f.l.Unlock(ctx, totp(pass, codeAt(t, secret, f.now))), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	wantCode(t, f.l.Unlock(ctx, recovery(pass, codes[0])), errcode.LockFactorWrong)
	f.now = f.now.Add(time.Minute)
	f.k.Fail(errors.New("down"))
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.SettingsKeychainUnavailable)
}

func TestClearFactorOfAnUnreadableKeychain(t *testing.T) {
	ctx := context.Background()
	f, _, _ := enrolled(t)
	f.k.Fail(errors.New("down"))
	wantCode(t, f.l.ClearFactor(ctx, creds(pass)), errcode.SettingsKeychainUnavailable)
}

func TestTheFactorIsReadOnlyWithAVerifierAtLaunch(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.k.Put(ctx, ports.LockFactorRef, `{"method":"totp","secret":"AAAA","recovery":[]}`)
	f.start()
	if st := f.l.State(); st.Factor != ports.LockFactorNone {
		t.Fatalf("a stale record without a verifier: %+v", st)
	}
}
