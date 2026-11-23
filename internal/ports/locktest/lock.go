// Package locktest provides a scripted fake ports.Lock for tests. It applies
// the transition table of ADR 0042, records each call with its secrets
// redacted, and touches no keychain and shows no operating-system prompt:
// it checks no passphrase and no factor, a test scripts the failure it needs.
package locktest

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sync"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Lock = (*Lock)(nil)

// Redacted replaces a passphrase or a code in the recorded calls.
const Redacted = "[redacted]"

// The methods of ports.Lock, as recorded and as scripted by Fail.
const (
	MethodState            = "State"
	MethodDecline          = "Decline"
	MethodSetPassphrase    = "SetPassphrase"
	MethodUnlock           = "Unlock"
	MethodLockNow          = "LockNow"
	MethodChangePassphrase = "ChangePassphrase"
	MethodDisable          = "Disable"
	MethodBeginTOTP        = "BeginTOTP"
	MethodConfirmTOTP      = "ConfirmTOTP"
	MethodBeginPlatform    = "BeginPlatform"
	MethodConfirmPlatform  = "ConfirmPlatform"
	MethodClearFactor      = "ClearFactor"
)

// DefaultEnrollment is what BeginTOTP returns unless SetEnrollment changed it.
var DefaultEnrollment = ports.TOTPEnrollment{ //nolint:gosec // G101: a test double's well-known sample secret, never a real credential

	Secret: "JBSWY3DPEHPK3PXP",
	URI:    "otpauth://totp/Kleia?secret=JBSWY3DPEHPK3PXP&issuer=Kleia",
}

// DefaultRecoveryCodes is what ConfirmTOTP and ConfirmPlatform return unless
// SetRecoveryCodes changed it.
var DefaultRecoveryCodes = []string{
	"aaaa-0001", "aaaa-0002", "aaaa-0003", "aaaa-0004", "aaaa-0005",
	"aaaa-0006", "aaaa-0007", "aaaa-0008", "aaaa-0009", "aaaa-0010",
}

// Call is one recorded call. Passphrases and codes are replaced by Redacted
// when given, left empty when not.
type Call struct {
	Method string
	// Credentials of a credential-checked call.
	Credentials ports.LockCredentials
	// Passphrase is the new passphrase of SetPassphrase or ChangePassphrase.
	Passphrase string
	// Code is the code of ConfirmTOTP.
	Code string
	// Reason is the prompt text of ConfirmPlatform, kept as given.
	Reason string
}

// Lock is the fake, safe for concurrent use. New starts it undecided, with
// no factor and no platform authenticator.
type Lock struct {
	mu         sync.Mutex
	state      ports.LockState
	pending    ports.LockFactor
	failures   map[string]error
	enrollment ports.TOTPEnrollment
	codes      []string
	calls      []Call
}

// New returns an undecided fake.
func New() *Lock {
	l := &Lock{
		failures:   map[string]error{},
		enrollment: DefaultEnrollment,
		codes:      slices.Clone(DefaultRecoveryCodes),
	}
	l.Set(ports.LockState{})
	return l
}

// Set forces the state and drops a pending enrollment. An empty field means
// its first value: undecided, no factor, no platform authenticator.
func (l *Lock) Set(st ports.LockState) {
	if st.Decision == "" {
		st.Decision = ports.LockUndecided
	}
	if st.Factor == "" {
		st.Factor = ports.LockFactorNone
	}
	if st.Platform == "" {
		st.Platform = ports.PlatformNone
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state = st
	l.pending = ports.LockFactorNone
}

// Fail makes every call of method fail with err, state unchanged, before
// the transition table is consulted; a nil err removes the script.
func (l *Lock) Fail(method string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		delete(l.failures, method)
		return
	}
	l.failures[method] = err
}

// SetEnrollment sets what BeginTOTP returns.
func (l *Lock) SetEnrollment(e ports.TOTPEnrollment) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.enrollment = e
}

// SetRecoveryCodes sets what ConfirmTOTP and ConfirmPlatform return.
func (l *Lock) SetRecoveryCodes(codes []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.codes = slices.Clone(codes)
}

// Calls returns the recorded calls, in order.
func (l *Lock) Calls() []Call {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

// State returns the current state.
func (l *Lock) State() ports.LockState {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, Call{Method: MethodState})
	return l.state
}

// Locked reports whether the decision is locked; it records no call.
func (l *Lock) Locked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state.Decision == ports.LockLocked
}

// Decline moves an undecided or open lock to open.
func (l *Lock) Decline(context.Context) error {
	return l.choose(Call{Method: MethodDecline}, ports.LockOpen)
}

// SetPassphrase moves an undecided or open lock to locked.
func (l *Lock) SetPassphrase(_ context.Context, passphrase string) error {
	return l.choose(Call{Method: MethodSetPassphrase, Passphrase: redact(passphrase)}, ports.LockLocked)
}

// Unlock moves a locked lock to unlocked; an unlocked one stays so.
func (l *Lock) Unlock(_ context.Context, creds ports.LockCredentials) error {
	return l.do(Call{Method: MethodUnlock, Credentials: redactCreds(creds)}, true, func() error {
		l.state.Decision = ports.LockUnlocked
		return nil
	})
}

// LockNow locks an enabled lock and drops a pending enrollment.
func (l *Lock) LockNow(context.Context) error {
	return l.do(Call{Method: MethodLockNow}, true, func() error {
		l.state.Decision = ports.LockLocked
		l.pending = ports.LockFactorNone
		return nil
	})
}

// ChangePassphrase accepts the change of an unlocked lock.
func (l *Lock) ChangePassphrase(_ context.Context, current ports.LockCredentials, next string) error {
	call := Call{Method: MethodChangePassphrase, Credentials: redactCreds(current), Passphrase: redact(next)}
	return l.do(call, false, func() error { return nil })
}

// Disable moves an unlocked lock to open, with no factor.
func (l *Lock) Disable(_ context.Context, current ports.LockCredentials) error {
	return l.do(Call{Method: MethodDisable, Credentials: redactCreds(current)}, false, func() error {
		l.state.Decision = ports.LockOpen
		l.state.Factor = ports.LockFactorNone
		l.pending = ports.LockFactorNone
		return nil
	})
}

// BeginTOTP makes a TOTP enrollment pending on an unlocked lock.
func (l *Lock) BeginTOTP(_ context.Context, current ports.LockCredentials) (ports.TOTPEnrollment, error) {
	var enrollment ports.TOTPEnrollment
	err := l.do(Call{Method: MethodBeginTOTP, Credentials: redactCreds(current)}, false, func() error {
		l.pending = ports.LockFactorTOTP
		enrollment = l.enrollment
		return nil
	})
	return enrollment, err
}

// ConfirmTOTP enrolls the pending TOTP factor and returns the recovery codes.
func (l *Lock) ConfirmTOTP(_ context.Context, code string) ([]string, error) {
	return l.confirm(Call{Method: MethodConfirmTOTP, Code: redact(code)}, ports.LockFactorTOTP)
}

// BeginPlatform makes a platform enrollment pending on an unlocked lock,
// when this operating system has a platform authenticator.
func (l *Lock) BeginPlatform(_ context.Context, current ports.LockCredentials) error {
	return l.do(Call{Method: MethodBeginPlatform, Credentials: redactCreds(current)}, false, func() error {
		if err := l.platformAvailable(); err != nil {
			return err
		}
		l.pending = ports.LockFactorPlatform
		return nil
	})
}

// ConfirmPlatform enrolls the pending platform factor and returns the
// recovery codes, when this operating system has a platform authenticator.
func (l *Lock) ConfirmPlatform(_ context.Context, reason string) ([]string, error) {
	return l.confirm(Call{Method: MethodConfirmPlatform, Reason: reason}, ports.LockFactorPlatform)
}

// ClearFactor removes the enrolled factor of an unlocked lock.
func (l *Lock) ClearFactor(_ context.Context, current ports.LockCredentials) error {
	return l.do(Call{Method: MethodClearFactor, Credentials: redactCreds(current)}, false, func() error {
		if l.state.Factor == ports.LockFactorNone {
			return refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorNone))
		}
		l.state.Factor = ports.LockFactorNone
		return nil
	})
}

// choose plays Decline or SetPassphrase: allowed before a passphrase is set,
// refused once one is.
func (l *Lock) choose(call Call, next ports.LockDecision) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.begin(call); err != nil {
		return err
	}
	switch l.state.Decision {
	case ports.LockUndecided, ports.LockOpen:
		l.state.Decision = next
		l.state.Factor = ports.LockFactorNone
		return nil
	case ports.LockLocked:
		return refuse(errcode.LockLocked)
	default:
		return refuse(errcode.LockAlreadyEnabled)
	}
}

// do plays a call that needs a passphrase set: refused before (not
// enabled), and while locked unless whileLocked; apply runs otherwise.
func (l *Lock) do(call Call, whileLocked bool, apply func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.begin(call); err != nil {
		return err
	}
	switch l.state.Decision {
	case ports.LockUndecided, ports.LockOpen:
		return refuse(errcode.LockNotEnabled)
	case ports.LockLocked:
		if !whileLocked {
			return refuse(errcode.LockLocked)
		}
	default:
	}
	return apply()
}

// confirm plays ConfirmTOTP or ConfirmPlatform: the pending enrollment of
// factor becomes the enrolled factor.
func (l *Lock) confirm(call Call, factor ports.LockFactor) ([]string, error) {
	var codes []string
	err := l.do(call, false, func() error {
		if factor == ports.LockFactorPlatform {
			if err := l.platformAvailable(); err != nil {
				return err
			}
		}
		if l.pending != factor {
			return refuse(errcode.LockNotEnrolled, "method", string(factor))
		}
		l.state.Factor = factor
		l.pending = ports.LockFactorNone
		codes = slices.Clone(l.codes)
		return nil
	})
	return codes, err
}

// begin records the call and returns its scripted failure, if any. The
// caller holds the mutex.
func (l *Lock) begin(call Call) error {
	l.calls = append(l.calls, call)
	return l.failures[call.Method]
}

// platformAvailable refuses when this operating system has no platform
// authenticator. The caller holds the mutex.
func (l *Lock) platformAvailable() error {
	if l.state.Platform == ports.PlatformNone {
		return refuse(errcode.LockFactorUnavailable, "os", runtime.GOOS, "method", string(ports.LockFactorPlatform))
	}
	return nil
}

func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("locktest: %w", errcode.New(code, params...))
}

func redact(secret string) string {
	if secret == "" {
		return ""
	}
	return Redacted
}

func redactCreds(c ports.LockCredentials) ports.LockCredentials {
	c.Passphrase = redact(c.Passphrase)
	c.Factor.Code = redact(c.Factor.Code)
	return c
}
