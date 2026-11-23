package ports

import "context"

// LockDecision is where the local lock stands (ADR 0042).
type LockDecision string

// The decisions of the lock.
const (
	// LockUndecided: the owner has not chosen yet; the shell asks once.
	LockUndecided LockDecision = "undecided"
	// LockOpen: the owner declined the lock; Kleia is never locked.
	LockOpen LockDecision = "open"
	// LockLocked: a passphrase is set and the app is locked.
	LockLocked LockDecision = "locked"
	// LockUnlocked: a passphrase is set and the owner unlocked the app.
	LockUnlocked LockDecision = "unlocked"
)

// LockFactor is the second factor enrolled, at most one.
type LockFactor string

// The second factors.
const (
	// LockFactorNone: no second factor; the passphrase alone unlocks.
	LockFactorNone LockFactor = "none"
	// LockFactorTOTP: a time-based one-time code (RFC 6238).
	LockFactorTOTP LockFactor = "totp"
	// LockFactorPlatform: the operating system's authenticator.
	LockFactorPlatform LockFactor = "platform"
)

// PlatformMethod is the platform authenticator this operating system offers.
type PlatformMethod string

// The platform authenticators.
const (
	// PlatformNone: no platform authenticator (Linux, or none set up).
	PlatformNone PlatformMethod = "none"
	// PlatformTouchID: Touch ID, on macOS.
	PlatformTouchID PlatformMethod = "touch_id"
	// PlatformWindowsHello: Windows Hello, on Windows.
	PlatformWindowsHello PlatformMethod = "windows_hello"
)

// FactorKind is the kind of answer given for the second factor.
type FactorKind string

// The kinds of second-factor answer.
const (
	// FactorAbsent: no answer, when no second factor is enrolled.
	FactorAbsent FactorKind = ""
	// FactorTOTP: a TOTP code.
	FactorTOTP FactorKind = "totp"
	// FactorRecovery: a single-use recovery code, valid for either factor.
	FactorRecovery FactorKind = "recovery"
	// FactorPlatform: the platform authenticator's prompt.
	FactorPlatform FactorKind = "platform"
)

// FactorAnswer is the owner's answer for the second factor.
type FactorAnswer struct {
	Kind FactorKind
	// Code is the TOTP or recovery code; empty for the platform.
	Code string
	// Reason is the localized text of the operating-system prompt, used only
	// when Kind is FactorPlatform.
	Reason string
}

// LockCredentials is what a credential-checked call takes: the passphrase,
// and the answer for the second factor when one is enrolled.
type LockCredentials struct {
	Passphrase string
	Factor     FactorAnswer
}

// LockState is the lock as the rest of the application sees it. The platform
// authenticator is available when Platform is not PlatformNone.
type LockState struct {
	Decision LockDecision
	Factor   LockFactor
	Platform PlatformMethod
}

// TOTPEnrollment is a TOTP secret waiting for its first code: the secret to
// type by hand and its otpauth:// URI for a QR code.
type TOTPEnrollment struct {
	Secret string
	URI    string
}

// Lock is the local unlock of this machine (ADR 0042): one owner, an optional
// passphrase chosen once, and at most one second factor. Every transition
// follows the table of the ADR; a call outside it fails with lock.not_enabled,
// lock.locked, lock.already_enabled or lock.not_enrolled and changes nothing.
// No tool is registered for it: only the window reaches it.
type Lock interface {
	// State returns the current state; Platform is read from the operating
	// system on each call.
	State() LockState
	// Locked reports whether the app is locked, without asking the operating
	// system anything: the gate reads it on every bound call and event.
	Locked() bool
	// Decline records that the owner leaves this Kleia unlocked.
	Decline(ctx context.Context) error
	// SetPassphrase sets the first passphrase and locks the app.
	SetPassphrase(ctx context.Context, passphrase string) error
	// Unlock checks the passphrase, then the second factor when one is
	// enrolled, in one call.
	Unlock(ctx context.Context, creds LockCredentials) error
	// LockNow locks the app and drops a pending enrollment.
	LockNow(ctx context.Context) error
	// ChangePassphrase replaces the passphrase.
	ChangePassphrase(ctx context.Context, current LockCredentials, next string) error
	// Disable turns the lock off: the app becomes open, every secret is
	// destroyed.
	Disable(ctx context.Context, current LockCredentials) error
	// BeginTOTP starts a TOTP enrollment and returns its secret.
	BeginTOTP(ctx context.Context, current LockCredentials) (TOTPEnrollment, error)
	// ConfirmTOTP checks the first code of the pending TOTP enrollment,
	// enrolls it in place of any previous factor, and returns the recovery
	// codes, shown once.
	ConfirmTOTP(ctx context.Context, code string) ([]string, error)
	// BeginPlatform starts an enrollment of the platform authenticator.
	BeginPlatform(ctx context.Context, current LockCredentials) error
	// ConfirmPlatform shows the operating-system prompt with reason, enrolls
	// the platform authenticator in place of any previous factor, and
	// returns the recovery codes, shown once.
	ConfirmPlatform(ctx context.Context, reason string) ([]string, error)
	// ClearFactor removes the second factor and its recovery codes.
	ClearFactor(ctx context.Context, current LockCredentials) error
}
