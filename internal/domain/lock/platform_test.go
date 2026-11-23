package lock

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/platformauthtest"
)

const reason = "Unlock Kleia"

func platformAnswer(p string) ports.LockCredentials {
	return ports.LockCredentials{Passphrase: p, Factor: ports.FactorAnswer{Kind: ports.FactorPlatform, Reason: reason}}
}

// withTouchID is an unlocked lock on a machine offering Touch ID with the
// finger set "set-1".
func withTouchID(t *testing.T) (*fixture, *platformauthtest.Fake) {
	t.Helper()
	ctx := context.Background()
	os := &platformauthtest.Fake{Offered: ports.PlatformTouchID, FingerSet: []byte("set-1")}
	f := newFixture(t)
	f.platform = os
	f.start()
	if err := f.l.SetPassphrase(ctx, pass); err != nil {
		t.Fatal(err)
	}
	if err := f.l.Unlock(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	return f, os
}

// platformEnrolled is withTouchID with the platform factor enrolled, the
// clock moved a minute on; it returns the recovery codes.
func platformEnrolled(t *testing.T) (*fixture, *platformauthtest.Fake, []string) {
	t.Helper()
	ctx := context.Background()
	f, os := withTouchID(t)
	if err := f.l.BeginPlatform(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	os.Results = []error{nil}
	codes, err := f.l.ConfirmPlatform(ctx, "Enroll it")
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Minute)
	return f, os, codes
}

func (f *fixture) attempts(t *testing.T) string {
	t.Helper()
	raw, err := f.k.Get(context.Background(), ports.LockAttemptsRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestWithoutAPlatformAuthenticator(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	wantCode(t, f.l.BeginPlatform(ctx, creds(pass)), errcode.LockNotEnabled)
	_ = f.l.SetPassphrase(ctx, pass)
	if !f.l.Locked() {
		t.Fatal("not locked after the passphrase")
	}
	wantCode(t, f.l.BeginPlatform(ctx, creds(pass)), errcode.LockLocked)
	_ = f.l.Unlock(ctx, creds(pass))
	if f.l.Locked() || f.l.State().Platform != ports.PlatformNone {
		t.Fatalf("state %+v", f.l.State())
	}
	params := wantParams(t, f.l.BeginPlatform(ctx, creds(pass)), errcode.LockFactorUnavailable)
	if params["os"] != runtime.GOOS || params["method"] != "platform" {
		t.Errorf("params %v", params)
	}
	_, err := f.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.LockFactorUnavailable)
	// An authenticator that answers no method offers none.
	f.l.deps.Platform = &platformauthtest.Fake{Offered: ""}
	if got := f.l.State().Platform; got != ports.PlatformNone {
		t.Errorf("platform %q", got)
	}
}

func TestEnrollThenUnlockWithThePlatform(t *testing.T) {
	ctx := context.Background()
	f, os := withTouchID(t)
	if got := f.l.State().Platform; got != ports.PlatformTouchID {
		t.Fatalf("platform %q", got)
	}
	_, err := f.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.LockNotEnrolled)
	if err := f.l.BeginPlatform(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	_, err = f.l.ConfirmTOTP(ctx, "123456")
	wantCode(t, err, errcode.LockNotEnrolled)
	os.Results = []error{nil}
	codes, err := f.l.ConfirmPlatform(ctx, "  Enroll it\n")
	if err != nil || len(codes) != recoveryCount {
		t.Fatalf("confirm: %v %d", err, len(codes))
	}
	rec := f.record(t)
	if rec.Method != ports.LockFactorPlatform || rec.Secret != "" || !bytes.Equal(rec.DomainState, []byte("set-1")) ||
		len(rec.Recovery) != recoveryCount {
		t.Fatalf("record %+v", rec)
	}
	if f.l.State().Factor != ports.LockFactorPlatform {
		t.Fatalf("factor %s", f.l.State().Factor)
	}
	_, err = f.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.LockNotEnrolled)
	_ = f.l.LockNow(ctx)
	wantCode(t, f.l.Unlock(ctx, platformAnswer("wrong horse battery")), errcode.LockPassphraseWrong)
	f.now = f.now.Add(time.Minute)
	os.Results = []error{nil}
	if err := f.l.Unlock(ctx, platformAnswer(pass)); err != nil || f.l.Locked() {
		t.Fatalf("unlock: %v", err)
	}
	if got := os.Reasons(); !slices.Equal(got, []string{"Enroll it", reason}) {
		t.Errorf("reasons %q", got)
	}
	if f.attempts(t) != "" {
		t.Errorf("a success kept the attempts %q", f.attempts(t))
	}
}

func TestADeclinedPromptIsAWrongFactor(t *testing.T) {
	ctx := context.Background()
	f, os, _ := platformEnrolled(t)
	// At the enrollment: not counted, the enrollment stays pending.
	if err := f.l.BeginPlatform(ctx, platformAnswer(pass)); err == nil {
		t.Fatal("an unscripted prompt was accepted")
	}
	f.now = f.now.Add(time.Minute)
	os.Results = []error{nil, ports.ErrPlatformDeclined, nil}
	if err := f.l.BeginPlatform(ctx, platformAnswer(pass)); err != nil {
		t.Fatal(err)
	}
	_, err := f.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.LockFactorWrong)
	if f.attempts(t) != "" {
		t.Errorf("a declined confirmation was counted: %q", f.attempts(t))
	}
	if _, err := f.l.ConfirmPlatform(ctx, reason); err != nil {
		t.Fatalf("the enrollment was not kept pending: %v", err)
	}
	// At the unlock: counted in the backoff.
	_ = f.l.LockNow(ctx)
	os.Results = []error{ports.ErrPlatformDeclined}
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorWrong)
	if !strings.HasPrefix(f.attempts(t), "1:") || !f.l.Locked() {
		t.Fatalf("attempts %q", f.attempts(t))
	}
}

func TestAnUnavailableAuthenticatorIsNotPromptedNorCounted(t *testing.T) {
	ctx := context.Background()
	f, os, codes := platformEnrolled(t)
	_ = f.l.LockNow(ctx)
	shown := len(os.Reasons())
	os.FingerSet = []byte("set-2")
	params := wantParams(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorUnavailable)
	if params["os"] != runtime.GOOS || params["method"] != "platform" {
		t.Errorf("params %v", params)
	}
	os.FingerSet, os.Offered = []byte("set-1"), ports.PlatformNone
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorUnavailable)
	f.l.deps.Platform = nil
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorUnavailable)
	if len(os.Reasons()) != shown || f.attempts(t) != "" {
		t.Fatalf("prompted %q, attempts %q", os.Reasons()[shown:], f.attempts(t))
	}
	// A recovery code still unlocks.
	if err := f.l.Unlock(ctx, recovery(pass, codes[0])); err != nil {
		t.Fatal(err)
	}
	if rec := f.record(t); rec.Method != ports.LockFactorPlatform || len(rec.Recovery) != recoveryCount-1 {
		t.Fatalf("record %+v", rec)
	}
}

func TestAnAnswerOfTheOtherKindIsWrong(t *testing.T) {
	ctx := context.Background()
	f, _, _ := platformEnrolled(t)
	_ = f.l.LockNow(ctx)
	wantCode(t, f.l.Unlock(ctx, totp(pass, "123456")), errcode.LockFactorWrong)

	g, _, _ := enrolled(t)
	_ = g.l.LockNow(ctx)
	wantCode(t, g.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorWrong)
}

func TestThePlatformReplacesTOTP(t *testing.T) {
	ctx := context.Background()
	f, secret, _ := enrolled(t)
	os := &platformauthtest.Fake{Offered: ports.PlatformWindowsHello, Results: []error{nil}}
	f.l.deps.Platform = os
	if err := f.l.BeginPlatform(ctx, totp(pass, codeAt(t, secret, f.now))); err != nil {
		t.Fatal(err)
	}
	if rec := f.record(t); rec.Method != ports.LockFactorTOTP {
		t.Fatalf("begin replaced the factor: %+v", rec)
	}
	if _, err := f.l.ConfirmPlatform(ctx, reason); err != nil {
		t.Fatal(err)
	}
	rec := f.record(t)
	if rec.Method != ports.LockFactorPlatform || rec.Secret != "" || rec.DomainState != nil || f.l.lastStep != 0 {
		t.Fatalf("record %+v, last step %d", rec, f.l.lastStep)
	}
}

func TestThePromptReasonIsValidated(t *testing.T) {
	ctx := context.Background()
	f, os, _ := platformEnrolled(t)
	_ = f.l.LockNow(ctx)
	shown := len(os.Reasons())
	for _, r := range []string{"", "  \t", strings.Repeat("é", maxReason+1), "a\x00b", "\xff"} {
		answer := ports.LockCredentials{Passphrase: pass, Factor: ports.FactorAnswer{Kind: ports.FactorPlatform, Reason: r}}
		wantCode(t, f.l.Unlock(ctx, answer), errcode.Internal)
	}
	if len(os.Reasons()) != shown || f.attempts(t) != "" {
		t.Fatalf("prompted %q, attempts %q", os.Reasons()[shown:], f.attempts(t))
	}
	os.Results = []error{nil}
	long := strings.Repeat("é", maxReason)
	answer := ports.LockCredentials{Passphrase: pass, Factor: ports.FactorAnswer{Kind: ports.FactorPlatform, Reason: long}}
	if err := f.l.Unlock(ctx, answer); err != nil {
		t.Fatalf("a reason of %d characters: %v", maxReason, err)
	}
	g, _ := withTouchID(t)
	_ = g.l.BeginPlatform(ctx, creds(pass))
	_, err := g.l.ConfirmPlatform(ctx, " ")
	wantCode(t, err, errcode.Internal)
}

func TestAFailedPromptIsNotAnAttempt(t *testing.T) {
	ctx := context.Background()
	f, os, _ := platformEnrolled(t)
	_ = f.l.LockNow(ctx)
	coded := errcode.New(errcode.LockFactorUnavailable, "os", "darwin", "method", "platform")
	os.Results = []error{context.Canceled, coded, errors.New("os error text")}
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.Cancelled)
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.LockFactorUnavailable)
	wantCode(t, f.l.Unlock(ctx, platformAnswer(pass)), errcode.Internal)
	if f.attempts(t) != "" || !f.l.Locked() {
		t.Fatalf("attempts %q", f.attempts(t))
	}
	g, gos := withTouchID(t)
	_ = g.l.BeginPlatform(ctx, creds(pass))
	gos.Results = []error{errors.New("os error text")}
	_, err := g.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.Internal)
	gos.Results = []error{nil}
	g.k.Fail(errors.New("down"))
	_, err = g.l.ConfirmPlatform(ctx, reason)
	wantCode(t, err, errcode.SettingsKeychainUnavailable)
	g.k.Fail(nil)
	g.l.deps.Rand = strings.NewReader("")
	gos.Results = []error{nil}
	if _, err := g.l.ConfirmPlatform(ctx, reason); err == nil {
		t.Fatal("codes that cannot be drawn were accepted")
	}
}

// blocking is an authenticator whose prompt waits for release, or for its
// context; ignoreCancel confirms when cancelled.
type blocking struct {
	started      chan string
	release      chan error
	ignoreCancel bool
}

func newBlocking() *blocking {
	return &blocking{started: make(chan string, 4), release: make(chan error, 4)}
}

func (*blocking) Method(context.Context) ports.PlatformMethod { return ports.PlatformWindowsHello }
func (*blocking) DomainState(context.Context) []byte          { return nil }

func (b *blocking) Prompt(ctx context.Context, reason string) error {
	b.started <- reason
	select {
	case err := <-b.release:
		return err
	case <-ctx.Done():
		if b.ignoreCancel {
			return nil
		}
		return ctx.Err()
	}
}

// helloEnrolled is a locked lock with Windows Hello enrolled, whose prompts
// block.
func helloEnrolled(t *testing.T) (*fixture, *blocking) {
	t.Helper()
	ctx := context.Background()
	f, _ := withTouchID(t)
	f.l.deps.Platform = &platformauthtest.Fake{Offered: ports.PlatformWindowsHello, Results: []error{nil}}
	if err := f.l.BeginPlatform(ctx, creds(pass)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.l.ConfirmPlatform(ctx, reason); err != nil {
		t.Fatal(err)
	}
	_ = f.l.LockNow(ctx)
	b := newBlocking()
	f.l.deps.Platform = b
	return f, b
}

// unlockAsync unlocks with a platform answer in a goroutine, once its
// prompt is shown.
func unlockAsync(t *testing.T, f *fixture, b *blocking) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f.l.Unlock(context.Background(), platformAnswer(pass)) }()
	select {
	case <-b.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the prompt was not shown")
	}
	return done
}

func TestLockNowCancelsThePromptInFlight(t *testing.T) {
	f, b := helloEnrolled(t)
	done := unlockAsync(t, f, b)
	// The mutex is free while the prompt is shown: LockNow answers at once.
	if err := f.l.LockNow(context.Background()); err != nil {
		t.Fatal(err)
	}
	wantCode(t, <-done, errcode.Cancelled)
	if !f.l.Locked() || f.attempts(t) != "" {
		t.Fatalf("locked %v, attempts %q", f.l.Locked(), f.attempts(t))
	}
}

func TestANewPromptCancelsTheOneInFlight(t *testing.T) {
	f, b := helloEnrolled(t)
	first := unlockAsync(t, f, b)
	second := unlockAsync(t, f, b)
	wantCode(t, <-first, errcode.Cancelled)
	b.release <- nil
	if err := <-second; err != nil || f.l.Locked() {
		t.Fatalf("second unlock: %v", err)
	}
}

func TestCloseCancelsThePromptAndVoidsALateAnswer(t *testing.T) {
	f, b := helloEnrolled(t)
	b.ignoreCancel = true
	done := unlockAsync(t, f, b)
	f.l.Close()
	wantCode(t, <-done, errcode.Cancelled)
	if !f.l.Locked() {
		t.Fatal("a voided answer unlocked")
	}
}
