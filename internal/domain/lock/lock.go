// Package lock is the local unlock of this machine (ADR 0042): the one-time
// choice between a passphrase and leaving Kleia unlocked, the Argon2id
// verifier in the keychain, the persisted backoff, and the state the
// window's gate reads.
//
// The decision is computed on read: a verifier in the keychain means locked
// or unlocked, whatever the settings say; without one, the remembered
// decline means open, and nothing means undecided. Unlocked is never
// persisted: a launch with a verifier is locked.
package lock

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// MinPassphrase is the minimum length of a passphrase, in characters.
const MinPassphrase = 8

var _ ports.Lock = (*Lock)(nil)

// Deps are what the lock needs.
type Deps struct {
	// Keychain holds the verifier, the factor and the attempts.
	Keychain ports.Keychain
	// Declined reads the remembered decline from the settings.
	Declined func() bool
	// SaveDeclined writes the decline to the settings.
	SaveDeclined func(bool) error
	// Now is the clock of the backoff; nil: time.Now.
	Now func() time.Time
	// Rand is the source of the salts; nil: crypto/rand.
	Rand io.Reader
}

// The phases the lock holds in memory.
const (
	phaseNone     int32 = iota // no verifier
	phaseLocked                // a verifier, locked
	phaseUnlocked              // a verifier, unlocked by the owner
)

// Lock implements ports.Lock. Its state is read without waiting, so that
// the gate never waits for a hash; the changes are serialized.
type Lock struct {
	deps   Deps
	params argonParams
	// op serializes the changes, the check of an attempt and its record.
	op     sync.Mutex
	phase  atomic.Int32
	cancel atomic.Pointer[func()]
}

// New reads the keychain once and returns the lock: locked when a verifier
// is there, and locked too when the keychain does not answer (fail closed).
// It never fails.
func New(deps Deps) *Lock {
	return newLock(deps, adrParams)
}

func newLock(deps Deps, params argonParams) *Lock {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Rand == nil {
		deps.Rand = rand.Reader
	}
	if deps.Declined == nil {
		deps.Declined = func() bool { return false }
	}
	if deps.SaveDeclined == nil {
		deps.SaveDeclined = func(bool) error { return nil }
	}
	l := &Lock{deps: deps, params: params}
	_, err := deps.Keychain.Get(context.Background(), ports.LockPassphraseRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		l.phase.Store(phaseNone)
	} else {
		l.phase.Store(phaseLocked)
	}
	return l
}

// SetCanceller sets what LockNow calls to stop the turn in progress.
func (l *Lock) SetCanceller(cancel func()) {
	l.cancel.Store(&cancel)
}

// State returns the current state. No second factor nor platform
// authenticator exists yet (E21-3, E21-4).
func (l *Lock) State() ports.LockState {
	return ports.LockState{Decision: l.decision(), Factor: ports.LockFactorNone, Platform: ports.PlatformNone}
}

func (l *Lock) decision() ports.LockDecision {
	switch l.phase.Load() {
	case phaseLocked:
		return ports.LockLocked
	case phaseUnlocked:
		return ports.LockUnlocked
	}
	if l.deps.Declined() {
		return ports.LockOpen
	}
	return ports.LockUndecided
}

// Decline remembers that the owner leaves this Kleia unlocked.
func (l *Lock) Decline(context.Context) error {
	l.op.Lock()
	defer l.op.Unlock()
	if err := l.choosing(); err != nil {
		return err
	}
	return l.saveDeclined()
}

// SetPassphrase stores the verifier of the first passphrase and locks.
func (l *Lock) SetPassphrase(ctx context.Context, passphrase string) error {
	l.op.Lock()
	defer l.op.Unlock()
	if err := l.choosing(); err != nil {
		return err
	}
	if err := long(passphrase); err != nil {
		return err
	}
	// A stale factor or backoff, left by a verifier deleted by hand, does
	// not apply to the new passphrase.
	for _, ref := range []ports.SecretRef{ports.LockFactorRef, ports.LockAttemptsRef} {
		if err := l.deps.Keychain.Delete(ctx, ref); err != nil {
			return unavailable(err)
		}
	}
	if err := l.store(ctx, passphrase); err != nil {
		return err
	}
	l.phase.Store(phaseLocked)
	return nil
}

// Unlock checks the passphrase of a locked lock; an unlocked one stays so.
func (l *Lock) Unlock(ctx context.Context, creds ports.LockCredentials) error {
	l.op.Lock()
	defer l.op.Unlock()
	switch l.phase.Load() {
	case phaseNone:
		return refuse(errcode.LockNotEnabled)
	case phaseUnlocked:
		return nil
	}
	if err := l.check(ctx, creds.Passphrase); err != nil {
		return err
	}
	l.phase.Store(phaseUnlocked)
	return nil
}

// LockNow locks, then cancels the turn in progress.
func (l *Lock) LockNow(context.Context) error {
	l.op.Lock()
	if l.phase.Load() == phaseNone {
		l.op.Unlock()
		return refuse(errcode.LockNotEnabled)
	}
	l.phase.Store(phaseLocked)
	l.op.Unlock()
	if cancel := l.cancel.Load(); cancel != nil && *cancel != nil {
		(*cancel)()
	}
	return nil
}

// ChangePassphrase replaces the passphrase of an unlocked lock.
func (l *Lock) ChangePassphrase(ctx context.Context, current ports.LockCredentials, next string) error {
	l.op.Lock()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	if err := long(next); err != nil {
		return err
	}
	if err := l.check(ctx, current.Passphrase); err != nil {
		return err
	}
	return l.store(ctx, next)
}

// Disable turns the lock off: the decline is written first, then the
// factor, the verifier and the attempts are deleted, so that a crash in
// between leaves a lock, never secrets without one.
func (l *Lock) Disable(ctx context.Context, current ports.LockCredentials) error {
	l.op.Lock()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	if err := l.check(ctx, current.Passphrase); err != nil {
		return err
	}
	if err := l.saveDeclined(); err != nil {
		return err
	}
	for _, ref := range []ports.SecretRef{ports.LockFactorRef, ports.LockPassphraseRef, ports.LockAttemptsRef} {
		if err := l.deps.Keychain.Delete(ctx, ref); err != nil {
			return unavailable(err)
		}
		if ref == ports.LockPassphraseRef {
			l.phase.Store(phaseNone)
		}
	}
	return nil
}

// BeginTOTP is refused until TOTP exists (E21-3).
func (l *Lock) BeginTOTP(context.Context, ports.LockCredentials) (ports.TOTPEnrollment, error) {
	return ports.TOTPEnrollment{}, l.factor(ports.LockFactorTOTP)
}

// ConfirmTOTP has no pending enrollment to confirm (E21-3).
func (l *Lock) ConfirmTOTP(context.Context, string) ([]string, error) {
	if err := l.enabledUnlocked(); err != nil {
		return nil, err
	}
	return nil, refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorTOTP))
}

// BeginPlatform is refused: no platform authenticator yet (E21-4).
func (l *Lock) BeginPlatform(context.Context, ports.LockCredentials) error {
	return l.factor(ports.LockFactorPlatform)
}

// ConfirmPlatform is refused: no platform authenticator yet (E21-4).
func (l *Lock) ConfirmPlatform(context.Context, string) ([]string, error) {
	return nil, l.factor(ports.LockFactorPlatform)
}

// ClearFactor has no factor to clear (E21-3).
func (l *Lock) ClearFactor(context.Context, ports.LockCredentials) error {
	if err := l.enabledUnlocked(); err != nil {
		return err
	}
	return refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorNone))
}

// factor refuses the enrollment of a factor this build does not offer.
func (l *Lock) factor(method ports.LockFactor) error {
	if err := l.enabledUnlocked(); err != nil {
		return err
	}
	return refuse(errcode.LockFactorUnavailable, "os", runtime.GOOS, "method", string(method))
}

func (l *Lock) enabledUnlocked() error {
	l.op.Lock()
	defer l.op.Unlock()
	return l.unlocked()
}

// choosing allows the one-time choice: before a passphrase is set only.
func (l *Lock) choosing() error {
	switch l.phase.Load() {
	case phaseLocked:
		return refuse(errcode.LockLocked)
	case phaseUnlocked:
		return refuse(errcode.LockAlreadyEnabled)
	}
	return nil
}

// unlocked allows a credential change: while unlocked only.
func (l *Lock) unlocked() error {
	switch l.phase.Load() {
	case phaseNone:
		return refuse(errcode.LockNotEnabled)
	case phaseLocked:
		return refuse(errcode.LockLocked)
	}
	return nil
}

func (l *Lock) saveDeclined() error {
	if err := l.deps.SaveDeclined(true); err != nil {
		return fmt.Errorf("lock: %w", errcode.Wrap(errcode.SettingsInvalid, fmt.Errorf("saving the decline: %w", err)))
	}
	return nil
}

// long refuses a passphrase under MinPassphrase characters.
func long(passphrase string) error {
	if utf8.RuneCountInString(passphrase) < MinPassphrase {
		return refuse(errcode.LockPassphraseTooShort, "min", strconv.Itoa(MinPassphrase))
	}
	return nil
}

// store writes the verifier of passphrase.
func (l *Lock) store(ctx context.Context, passphrase string) error {
	verifier, err := newVerifier(passphrase, l.params, l.deps.Rand)
	if err != nil {
		return err
	}
	if err := l.deps.Keychain.Put(ctx, ports.LockPassphraseRef, verifier); err != nil {
		return unavailable(err)
	}
	return nil
}

// check is the credential check of Unlock, ChangePassphrase and Disable:
// the backoff first, then the passphrase against the verifier. A failure is
// recorded before it is returned; a success resets the attempts. The caller
// holds op, so that the check and its record are one step.
func (l *Lock) check(ctx context.Context, passphrase string) error {
	a, recorded, err := l.readAttempts(ctx)
	if err != nil {
		return err
	}
	if err := l.wait(a); err != nil {
		return err
	}
	verifier, err := l.deps.Keychain.Get(ctx, ports.LockPassphraseRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		// Deleted by hand: the stored choice applies again (ADR 0042).
		l.phase.Store(phaseNone)
		return refuse(errcode.LockNotEnabled)
	}
	if err != nil {
		return unavailable(err)
	}
	// A malformed verifier is refused as a wrong passphrase.
	if ok, _ := matches(verifier, passphrase); !ok {
		if err := l.fail(ctx, a); err != nil {
			return err
		}
		return refuse(errcode.LockPassphraseWrong)
	}
	if recorded {
		if err := l.deps.Keychain.Delete(ctx, ports.LockAttemptsRef); err != nil {
			return unavailable(err)
		}
	}
	return nil
}
