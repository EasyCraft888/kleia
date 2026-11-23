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
	// Platform is the authenticator of this operating system (E21-4); nil:
	// none.
	Platform ports.PlatformAuthenticator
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
	// factorNow is the factor last read from or written to lock/factor.
	factorNow atomic.Pointer[ports.LockFactor]
	// pending is the enrollment begun and not confirmed; guarded by op.
	pending *pending
	// lastStep is the last TOTP step accepted, in memory only, so that a
	// code is never accepted twice; guarded by op.
	lastStep int64
	// gen counts the calls that took op; a prompt whose gen moved while op
	// was released has its answer voided. Guarded by op.
	gen uint64
	// inflight cancels the platform prompt shown, if any; guarded by op.
	inflight context.CancelFunc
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
	l.setFactor(ports.LockFactorNone)
	ctx := context.Background()
	_, err := deps.Keychain.Get(ctx, ports.LockPassphraseRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		l.phase.Store(phaseNone)
		return l
	}
	l.phase.Store(phaseLocked)
	if err == nil {
		// The factor the unlock screen asks for; the check reads it again.
		_, _ = l.readFactor(ctx)
	}
	return l
}

// SetCanceller sets what LockNow calls to stop the turn in progress.
func (l *Lock) SetCanceller(cancel func()) {
	l.cancel.Store(&cancel)
}

// State returns the current state; the platform authenticator is read from
// the operating system, never stored.
func (l *Lock) State() ports.LockState {
	factor := ports.LockFactorNone
	if l.phase.Load() != phaseNone {
		factor = *l.factorNow.Load()
	}
	return ports.LockState{Decision: l.decision(), Factor: factor, Platform: l.platformMethod(context.Background())}
}

// Locked reports whether the app is locked, without waiting.
func (l *Lock) Locked() bool {
	return l.phase.Load() == phaseLocked
}

// acquire takes op for a call, and cancels the platform prompt in flight:
// any call to the lock while a prompt is shown (LockNow, a new prompt,
// Close…) cancels it and voids its answer.
func (l *Lock) acquire() {
	l.op.Lock()
	l.gen++
	if l.inflight != nil {
		l.inflight()
		l.inflight = nil
	}
}

// Close cancels the platform prompt in flight, at shutdown.
func (l *Lock) Close() {
	l.acquire()
	l.op.Unlock()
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
	l.acquire()
	defer l.op.Unlock()
	if err := l.choosing(); err != nil {
		return err
	}
	return l.saveDeclined()
}

// SetPassphrase stores the verifier of the first passphrase and locks.
func (l *Lock) SetPassphrase(ctx context.Context, passphrase string) error {
	l.acquire()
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
	l.setFactor(ports.LockFactorNone)
	if err := l.store(ctx, passphrase); err != nil {
		return err
	}
	l.phase.Store(phaseLocked)
	return nil
}

// Unlock checks the passphrase, then the factor, of a locked lock; an
// unlocked one stays so.
func (l *Lock) Unlock(ctx context.Context, creds ports.LockCredentials) error {
	l.acquire()
	defer l.op.Unlock()
	switch l.phase.Load() {
	case phaseNone:
		return refuse(errcode.LockNotEnabled)
	case phaseUnlocked:
		return nil
	}
	if err := l.checkCredentials(ctx, creds); err != nil {
		return err
	}
	l.phase.Store(phaseUnlocked)
	return nil
}

// LockNow locks, drops a pending enrollment, then cancels the turn in
// progress.
func (l *Lock) LockNow(context.Context) error {
	l.acquire()
	if l.phase.Load() == phaseNone {
		l.op.Unlock()
		return refuse(errcode.LockNotEnabled)
	}
	l.phase.Store(phaseLocked)
	l.pending = nil
	l.op.Unlock()
	if cancel := l.cancel.Load(); cancel != nil && *cancel != nil {
		(*cancel)()
	}
	return nil
}

// ChangePassphrase replaces the passphrase of an unlocked lock.
func (l *Lock) ChangePassphrase(ctx context.Context, current ports.LockCredentials, next string) error {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	l.pending = nil
	if err := long(next); err != nil {
		return err
	}
	if err := l.checkCredentials(ctx, current); err != nil {
		return err
	}
	return l.store(ctx, next)
}

// Disable turns the lock off: the decline is written first, then the
// factor, the verifier and the attempts are deleted, so that a crash in
// between leaves a lock, never secrets without one.
func (l *Lock) Disable(ctx context.Context, current ports.LockCredentials) error {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	l.pending = nil
	if err := l.checkCredentials(ctx, current); err != nil {
		return err
	}
	if err := l.saveDeclined(); err != nil {
		return err
	}
	for _, ref := range []ports.SecretRef{ports.LockFactorRef, ports.LockPassphraseRef, ports.LockAttemptsRef} {
		if err := l.deps.Keychain.Delete(ctx, ref); err != nil {
			return unavailable(err)
		}
		if ref == ports.LockFactorRef {
			l.setFactor(ports.LockFactorNone)
			l.lastStep = 0
		}
		if ref == ports.LockPassphraseRef {
			l.phase.Store(phaseNone)
		}
	}
	return nil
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

// checkCredentials is the one credential check of Unlock,
// ChangePassphrase, Disable, ClearFactor, BeginTOTP and BeginPlatform: the
// backoff first, then the passphrase against the verifier, then the
// enrolled factor (a recovery code is consumed before the check succeeds;
// the platform prompt is shown with op released, see prompt). A failure is
// recorded before it is returned; a success resets the attempts. The caller
// holds op, so that the check and its record are one step.
func (l *Lock) checkCredentials(ctx context.Context, creds ports.LockCredentials) error {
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
	if ok, _ := matches(verifier, creds.Passphrase); !ok {
		if err := l.fail(ctx, a); err != nil {
			return err
		}
		return refuse(errcode.LockPassphraseWrong)
	}
	wrong, err := l.checkFactor(ctx, creds.Factor)
	if err != nil {
		return err
	}
	if wrong {
		if err := l.fail(ctx, a); err != nil {
			return err
		}
		return refuse(errcode.LockFactorWrong)
	}
	if recorded {
		if err := l.deps.Keychain.Delete(ctx, ports.LockAttemptsRef); err != nil {
			return unavailable(err)
		}
	}
	return nil
}
