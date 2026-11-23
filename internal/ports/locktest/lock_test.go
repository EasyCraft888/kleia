package locktest_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/locktest"
)

func creds() ports.LockCredentials {
	return ports.LockCredentials{
		Passphrase: "correct horse battery",
		Factor:     ports.FactorAnswer{Kind: ports.FactorTOTP, Code: "123456"},
	}
}

func unlocked(platform ports.PlatformMethod) *locktest.Lock {
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockUnlocked, Platform: platform})
	return l
}

func expectCode(t *testing.T, err error, code errcode.Code) *errcode.Error {
	t.Helper()
	coded, ok := errcode.As(err)
	if !ok || coded.Code != code {
		t.Fatalf("err = %v, expected %s", err, code)
	}
	return coded
}

func TestNewIsUndecidedWithNothingEnrolled(t *testing.T) {
	got := locktest.New().State()
	want := ports.LockState{Decision: ports.LockUndecided, Factor: ports.LockFactorNone, Platform: ports.PlatformNone}
	if got != want {
		t.Errorf("State() = %+v, expected %+v", got, want)
	}
}

func TestScriptedFailureLeavesTheStateAndCanBeRemoved(t *testing.T) {
	ctx := context.Background()
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockLocked})
	wrong := errcode.New(errcode.LockPassphraseWrong)
	l.Fail(locktest.MethodUnlock, wrong)

	if err := l.Unlock(ctx, creds()); !errors.Is(err, wrong) {
		t.Fatalf("Unlock = %v, expected the scripted error", err)
	}
	if got := l.State().Decision; got != ports.LockLocked {
		t.Fatalf("decision = %s after a scripted failure", got)
	}
	l.Fail(locktest.MethodUnlock, nil)
	if err := l.Unlock(ctx, creds()); err != nil {
		t.Fatalf("Unlock after the script was removed = %v", err)
	}
	if got := l.State().Decision; got != ports.LockUnlocked {
		t.Errorf("decision = %s, expected unlocked", got)
	}
}

func TestScriptedFailureComesBeforeTheTable(t *testing.T) {
	l := unlocked(ports.PlatformTouchID)
	backoff := errcode.New(errcode.LockBackoff, "wait_ms", "1000")
	l.Fail(locktest.MethodBeginTOTP, backoff)
	if _, err := l.BeginTOTP(context.Background(), creds()); !errors.Is(err, backoff) {
		t.Fatalf("BeginTOTP = %v, expected the scripted error", err)
	}
	if _, err := l.ConfirmTOTP(context.Background(), "123456"); err == nil {
		t.Error("ConfirmTOTP accepted an enrollment the scripted failure never began")
	}
}

func TestCallsAreRecordedWithSecretsRedacted(t *testing.T) {
	ctx := context.Background()
	l := locktest.New()
	_ = l.SetPassphrase(ctx, "first passphrase")
	_ = l.Unlock(ctx, creds())
	_ = l.ChangePassphrase(ctx, creds(), "next passphrase")
	_, _ = l.BeginTOTP(ctx, ports.LockCredentials{Passphrase: "correct horse battery"})
	_, _ = l.ConfirmTOTP(ctx, "654321")
	_, _ = l.ConfirmPlatform(ctx, "unlock Kleia")

	redactedCreds := ports.LockCredentials{
		Passphrase: locktest.Redacted,
		Factor:     ports.FactorAnswer{Kind: ports.FactorTOTP, Code: locktest.Redacted},
	}
	want := []locktest.Call{
		{Method: locktest.MethodSetPassphrase, Passphrase: locktest.Redacted},
		{Method: locktest.MethodUnlock, Credentials: redactedCreds},
		{Method: locktest.MethodChangePassphrase, Credentials: redactedCreds, Passphrase: locktest.Redacted},
		{Method: locktest.MethodBeginTOTP, Credentials: ports.LockCredentials{Passphrase: locktest.Redacted}},
		{Method: locktest.MethodConfirmTOTP, Code: locktest.Redacted},
		{Method: locktest.MethodConfirmPlatform, Reason: "unlock Kleia"},
	}
	if got := l.Calls(); !slices.Equal(got, want) {
		t.Errorf("Calls() =\n%+v\nexpected\n%+v", got, want)
	}
	_ = l.State()
	if calls := l.Calls(); calls[len(calls)-1].Method != locktest.MethodState {
		t.Errorf("State was not recorded: %+v", calls[len(calls)-1])
	}
}

func TestTOTPEnrollmentReturnsTheScriptedSecretAndCodes(t *testing.T) {
	ctx := context.Background()
	l := unlocked(ports.PlatformNone)
	enrollment := ports.TOTPEnrollment{Secret: "S", URI: "otpauth://totp/x?secret=S"}
	l.SetEnrollment(enrollment)
	l.SetRecoveryCodes([]string{"one", "two"})

	got, err := l.BeginTOTP(ctx, creds())
	if err != nil || got != enrollment {
		t.Fatalf("BeginTOTP = %+v, %v", got, err)
	}
	codes, err := l.ConfirmTOTP(ctx, "123456")
	if err != nil || !slices.Equal(codes, []string{"one", "two"}) {
		t.Fatalf("ConfirmTOTP = %v, %v", codes, err)
	}
	if got := l.State().Factor; got != ports.LockFactorTOTP {
		t.Errorf("factor = %s, expected totp", got)
	}
	_, err = l.ConfirmTOTP(ctx, "123456")
	coded := expectCode(t, err, errcode.LockNotEnrolled)
	if coded.Params["method"] != "totp" {
		t.Errorf("params = %v", coded.Params)
	}
}

func TestPlatformEnrollmentReplacesTheFactor(t *testing.T) {
	ctx := context.Background()
	l := unlocked(ports.PlatformWindowsHello)
	l.Set(ports.LockState{Decision: ports.LockUnlocked, Factor: ports.LockFactorTOTP, Platform: ports.PlatformWindowsHello})

	_, err := l.ConfirmPlatform(ctx, "unlock Kleia")
	if coded := expectCode(t, err, errcode.LockNotEnrolled); coded.Params["method"] != "platform" {
		t.Errorf("params = %v", coded.Params)
	}
	if err := l.BeginPlatform(ctx, creds()); err != nil {
		t.Fatalf("BeginPlatform = %v", err)
	}
	codes, err := l.ConfirmPlatform(ctx, "unlock Kleia")
	if err != nil || !slices.Equal(codes, locktest.DefaultRecoveryCodes) {
		t.Fatalf("ConfirmPlatform = %v, %v", codes, err)
	}
	if got := l.State().Factor; got != ports.LockFactorPlatform {
		t.Errorf("factor = %s, expected platform", got)
	}
}

func TestPlatformUnavailableIsRefusedWithTheOS(t *testing.T) {
	ctx := context.Background()
	l := unlocked(ports.PlatformNone)
	for name, call := range map[string]func() error{
		"BeginPlatform": func() error { return l.BeginPlatform(ctx, creds()) },
		"ConfirmPlatform": func() error {
			_, err := l.ConfirmPlatform(ctx, "unlock Kleia")
			return err
		},
	} {
		coded := expectCode(t, call(), errcode.LockFactorUnavailable)
		if coded.Params["os"] != runtime.GOOS || coded.Params["method"] != "platform" {
			t.Errorf("%s: params = %v", name, coded.Params)
		}
	}
}

func TestClearFactorAndDisableDropTheFactor(t *testing.T) {
	ctx := context.Background()
	l := locktest.New()
	l.Set(ports.LockState{Decision: ports.LockUnlocked, Factor: ports.LockFactorTOTP})
	if err := l.ClearFactor(ctx, creds()); err != nil {
		t.Fatalf("ClearFactor = %v", err)
	}
	err := l.ClearFactor(ctx, creds())
	if coded := expectCode(t, err, errcode.LockNotEnrolled); coded.Params["method"] != "none" {
		t.Errorf("params = %v", coded.Params)
	}

	l.Set(ports.LockState{Decision: ports.LockUnlocked, Factor: ports.LockFactorPlatform})
	if err := l.Disable(ctx, creds()); err != nil {
		t.Fatalf("Disable = %v", err)
	}
	want := ports.LockState{Decision: ports.LockOpen, Factor: ports.LockFactorNone, Platform: ports.PlatformNone}
	if got := l.State(); got != want {
		t.Errorf("State() = %+v, expected %+v", got, want)
	}
}

func TestSetDropsAPendingEnrollment(t *testing.T) {
	ctx := context.Background()
	l := unlocked(ports.PlatformNone)
	if _, err := l.BeginTOTP(ctx, creds()); err != nil {
		t.Fatal(err)
	}
	l.Set(ports.LockState{Decision: ports.LockUnlocked})
	_, err := l.ConfirmTOTP(ctx, "123456")
	_ = expectCode(t, err, errcode.LockNotEnrolled)
}

func TestLockedReadsTheDecisionWithoutRecordingACall(t *testing.T) {
	l := locktest.New()
	if l.Locked() {
		t.Error("an undecided fake is locked")
	}
	l.Set(ports.LockState{Decision: ports.LockLocked})
	if !l.Locked() {
		t.Error("a locked fake is not locked")
	}
	if calls := l.Calls(); len(calls) != 0 {
		t.Errorf("Locked recorded %+v", calls)
	}
}
