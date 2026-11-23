package lock

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/keychaintest"
)

// cheap keeps the unit tests fast; the acceptance scenarios run the ADR's
// parameters.
var cheap = argonParams{memory: 64, time: 1, threads: 1}

const pass = "correct horse battery"

type fixture struct {
	k        *keychaintest.Keychain
	declined bool
	saveErr  error
	now      time.Time
	l        *Lock
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{k: keychaintest.New(), now: time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)}
	f.start()
	return f
}

func (f *fixture) start() {
	f.l = newLock(Deps{
		Keychain: f.k,
		Declined: func() bool { return f.declined },
		SaveDeclined: func(d bool) error {
			if f.saveErr != nil {
				return f.saveErr
			}
			f.declined = d
			return nil
		},
		Now:  func() time.Time { return f.now },
		Rand: rand.Reader,
	}, cheap)
}

func (f *fixture) decision() ports.LockDecision { return f.l.State().Decision }

func creds(p string) ports.LockCredentials { return ports.LockCredentials{Passphrase: p} }

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	wantParams(t, err, code)
}

// wantParams checks the code and returns the parameters of the refusal.
func wantParams(t *testing.T, err error, code errcode.Code) map[string]string {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
	return coded.Params
}

func TestNewDefaultsAndADRParameters(t *testing.T) {
	l := New(Deps{Keychain: keychaintest.New()})
	if l.params != adrParams || l.deps.Now == nil || l.deps.Rand == nil || l.deps.Declined() || l.deps.SaveDeclined(true) != nil {
		t.Fatalf("defaults: %+v", l.params)
	}
	if st := l.State(); st.Decision != ports.LockUndecided || st.Factor != ports.LockFactorNone || st.Platform != ports.PlatformNone {
		t.Fatalf("state %+v", st)
	}
}

func TestTheOneTimeChoice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if err := f.l.Decline(ctx); err != nil || f.decision() != ports.LockOpen {
		t.Fatalf("decline: %v %s", err, f.decision())
	}
	wantCode(t, f.l.SetPassphrase(ctx, "short"), errcode.LockPassphraseTooShort)
	// Eight characters, not eight bytes.
	wantCode(t, f.l.SetPassphrase(ctx, "ééééééé"), errcode.LockPassphraseTooShort)
	if err := f.l.SetPassphrase(ctx, pass); err != nil || f.decision() != ports.LockLocked {
		t.Fatalf("set: %v %s", err, f.decision())
	}
	wantCode(t, f.l.Decline(ctx), errcode.LockLocked)
	wantCode(t, f.l.SetPassphrase(ctx, pass), errcode.LockLocked)
	if err := f.l.Unlock(ctx, creds(pass)); err != nil || f.decision() != ports.LockUnlocked {
		t.Fatalf("unlock: %v %s", err, f.decision())
	}
	if err := f.l.Unlock(ctx, creds("anything")); err != nil {
		t.Fatalf("an unlocked lock stays unlocked: %v", err)
	}
	wantCode(t, f.l.Decline(ctx), errcode.LockAlreadyEnabled)
	wantCode(t, f.l.SetPassphrase(ctx, pass), errcode.LockAlreadyEnabled)
	f.start()
	if f.decision() != ports.LockLocked {
		t.Fatalf("relaunch: %s", f.decision())
	}
}

func TestTheDeclineIsSavedOrRefused(t *testing.T) {
	f := newFixture(t)
	f.saveErr = errors.New("disk full")
	wantCode(t, f.l.Decline(context.Background()), errcode.SettingsInvalid)
	if f.decision() != ports.LockUndecided {
		t.Fatalf("decision %s", f.decision())
	}
}

func TestAKeychainErrorAtLaunchLocks(t *testing.T) {
	f := newFixture(t)
	f.k.Fail(errors.New("down"))
	f.start()
	if f.decision() != ports.LockLocked {
		t.Fatalf("decision %s", f.decision())
	}
	wantCode(t, f.l.Unlock(context.Background(), creds(pass)), errcode.SettingsKeychainUnavailable)
}

func TestTheKeychainFailsWhileSettingThePassphrase(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.k.Fail(errors.New("down"))
	wantCode(t, f.l.SetPassphrase(ctx, pass), errcode.SettingsKeychainUnavailable)
	if f.decision() != ports.LockUndecided {
		t.Fatalf("decision %s", f.decision())
	}
	f.l.deps.Rand = strings.NewReader("")
	f.k.Fail(nil)
	if err := f.l.SetPassphrase(ctx, pass); err == nil {
		t.Fatal("a salt that cannot be read was accepted")
	}
}

func TestAVerifierDeletedByHandReturnsToTheStoredChoice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.k.Delete(ctx, ports.LockPassphraseRef)
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.LockNotEnabled)
	if f.decision() != ports.LockUndecided {
		t.Fatalf("decision %s", f.decision())
	}
}

func TestBackoffDoublesAndResets(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	for i, want := range []string{"1000", "2000", "4000", "8000", "16000", "32000", "60000", "60000"} {
		wantCode(t, f.l.Unlock(ctx, creds("wrong passphrase")), errcode.LockPassphraseWrong)
		wait := wantParams(t, f.l.Unlock(ctx, creds(pass)), errcode.LockBackoff)["wait_ms"]
		if wait != want {
			t.Fatalf("failure %d: wait %s, want %s", i+1, wait, want)
		}
		f.now = f.now.Add(time.Minute)
	}
	if err := f.l.Unlock(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.k.Get(ctx, ports.LockAttemptsRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("attempts kept after a success: %v", err)
	}
}

func TestAnUnreadableBackoffWaitsTheCapOnce(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.k.Put(ctx, ports.LockAttemptsRef, "garbage")
	wait := wantParams(t, f.l.Unlock(ctx, creds(pass)), errcode.LockBackoff)["wait_ms"]
	if wait != "60000" {
		t.Fatalf("wait %s", wait)
	}
	f.now = f.now.Add(maxDelay)
	if err := f.l.Unlock(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
}

func TestABackoffFromTheFutureIsCapped(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.k.Put(ctx, ports.LockAttemptsRef, attempts{failures: 1, notBefore: f.now.Add(time.Hour)}.String())
	wait := wantParams(t, f.l.Unlock(ctx, creds(pass)), errcode.LockBackoff)["wait_ms"]
	if wait != "60000" {
		t.Fatalf("wait %s", wait)
	}
}

// failingPut is a keychain whose writes fail, its reads answering.
type failingPut struct{ *keychaintest.Keychain }

func (failingPut) Put(context.Context, ports.SecretRef, string) error { return errors.New("read-only") }

// failingDelete is a keychain whose deletions fail.
type failingDelete struct {
	*keychaintest.Keychain
	ref ports.SecretRef
}

func (k failingDelete) Delete(ctx context.Context, ref ports.SecretRef) error {
	if ref == k.ref {
		return errors.New("busy")
	}
	return k.Keychain.Delete(ctx, ref)
}

func TestTheBackoffMustBeWritten(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_ = f.l.SetPassphrase(ctx, pass)
	f.l.deps.Keychain = failingPut{f.k}
	wantCode(t, f.l.Unlock(ctx, creds("wrong passphrase")), errcode.SettingsKeychainUnavailable)
	_ = f.k.Put(ctx, ports.LockAttemptsRef, "garbage")
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.SettingsKeychainUnavailable)
	f.l.deps.Keychain = failingDelete{f.k, ports.LockAttemptsRef}
	_ = f.k.Put(ctx, ports.LockAttemptsRef, "1:0")
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.SettingsKeychainUnavailable)
	if f.decision() != ports.LockLocked {
		t.Fatalf("decision %s", f.decision())
	}
	wantCode(t, f.l.SetPassphrase(ctx, pass), errcode.LockLocked)
}

func TestAStaleFactorOrBackoffMustBeCleared(t *testing.T) {
	f := newFixture(t)
	f.l.deps.Keychain = failingDelete{f.k, ports.LockFactorRef}
	wantCode(t, f.l.SetPassphrase(context.Background(), pass), errcode.SettingsKeychainUnavailable)
}

func TestChangePassphrase(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	wantCode(t, f.l.ChangePassphrase(ctx, creds(pass), "another passphrase"), errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	wantCode(t, f.l.ChangePassphrase(ctx, creds(pass), "another passphrase"), errcode.LockLocked)
	_ = f.l.Unlock(ctx, creds(pass))
	wantCode(t, f.l.ChangePassphrase(ctx, creds(pass), "short"), errcode.LockPassphraseTooShort)
	wantCode(t, f.l.ChangePassphrase(ctx, creds("wrong passphrase"), "another passphrase"), errcode.LockPassphraseWrong)
	f.now = f.now.Add(time.Minute)
	if err := f.l.ChangePassphrase(ctx, creds(pass), "another passphrase"); err != nil {
		t.Fatal(err)
	}
	_ = f.l.LockNow(ctx)
	wantCode(t, f.l.Unlock(ctx, creds(pass)), errcode.LockPassphraseWrong)
	f.now = f.now.Add(time.Minute)
	if err := f.l.Unlock(ctx, creds("another passphrase")); err != nil {
		t.Fatal(err)
	}
}

func TestDisableWritesTheDeclineFirst(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	wantCode(t, f.l.Disable(ctx, creds(pass)), errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.l.Unlock(ctx, creds(pass))
	_ = f.k.Put(ctx, ports.LockFactorRef, "{}")
	f.saveErr = errors.New("disk full")
	wantCode(t, f.l.Disable(ctx, creds(pass)), errcode.SettingsInvalid)
	if _, err := f.k.Get(ctx, ports.LockFactorRef); err != nil {
		t.Fatalf("a secret was deleted before the decline was saved: %v", err)
	}
	f.saveErr = nil
	f.l.deps.Keychain = failingDelete{f.k, ports.LockAttemptsRef}
	wantCode(t, f.l.Disable(ctx, creds(pass)), errcode.SettingsKeychainUnavailable)
	if f.decision() != ports.LockOpen {
		t.Fatalf("the verifier is gone, the decision is %s", f.decision())
	}
	f.l.deps.Keychain = f.k
	f.start()
	if f.decision() != ports.LockOpen || !f.declined {
		t.Fatalf("relaunch: %s", f.decision())
	}
	for _, ref := range []ports.SecretRef{ports.LockFactorRef, ports.LockPassphraseRef} {
		if _, err := f.k.Get(ctx, ref); !errors.Is(err, ports.ErrSecretNotFound) {
			t.Errorf("%s kept: %v", ref, err)
		}
	}
}

func TestLockNowCancelsTheTurn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cancelled := 0
	f.l.SetCanceller(func() { cancelled++ })
	wantCode(t, f.l.LockNow(ctx), errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	_ = f.l.Unlock(ctx, creds(pass))
	if err := f.l.LockNow(ctx); err != nil || f.decision() != ports.LockLocked || cancelled != 1 {
		t.Fatalf("lock now: %v %s %d", err, f.decision(), cancelled)
	}
	f.l.SetCanceller(nil)
	if err := f.l.LockNow(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestNoFactorYet(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, err := f.l.BeginTOTP(ctx, creds(pass))
	wantCode(t, err, errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	wantCode(t, f.l.BeginPlatform(ctx, creds(pass)), errcode.LockLocked)
	_, err = f.l.ConfirmTOTP(ctx, "123456")
	wantCode(t, err, errcode.LockLocked)
	wantCode(t, f.l.ClearFactor(ctx, creds(pass)), errcode.LockLocked)
	_ = f.l.Unlock(ctx, creds(pass))
	_, err = f.l.BeginTOTP(ctx, creds(pass))
	wantCode(t, err, errcode.LockFactorUnavailable)
	wantCode(t, f.l.BeginPlatform(ctx, creds(pass)), errcode.LockFactorUnavailable)
	_, err = f.l.ConfirmPlatform(ctx, "unlock")
	wantCode(t, err, errcode.LockFactorUnavailable)
	_, err = f.l.ConfirmTOTP(ctx, "123456")
	if method := wantParams(t, err, errcode.LockNotEnrolled)["method"]; method != "totp" {
		t.Fatalf("method %s", method)
	}
	if method := wantParams(t, f.l.ClearFactor(ctx, creds(pass)), errcode.LockNotEnrolled)["method"]; method != "none" {
		t.Fatalf("method %s", method)
	}
}
