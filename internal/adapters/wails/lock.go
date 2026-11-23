package wails

import (
	"context"

	"github.com/easycraft/kleia/internal/ports"
)

// LockStateView is the lock as the window reads it (ADR 0042).
type LockStateView struct {
	// Decision is undecided, open, locked or unlocked.
	Decision string `json:"decision"`
	// Factor is none, totp or platform.
	Factor string `json:"factor"`
	// Platform is none, touch_id or windows_hello.
	Platform string `json:"platform"`
}

// FactorAnswerView is the answer for the second factor.
type FactorAnswerView struct {
	// Kind is "", totp, recovery or platform.
	Kind   string `json:"kind"`
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// LockCredentialsView is what a credential-checked call takes.
type LockCredentialsView struct {
	Passphrase string           `json:"passphrase"`
	Factor     FactorAnswerView `json:"factor"`
}

func (v LockCredentialsView) credentials() ports.LockCredentials {
	return ports.LockCredentials{Passphrase: v.Passphrase, Factor: ports.FactorAnswer{
		Kind: ports.FactorKind(v.Factor.Kind), Code: v.Factor.Code, Reason: v.Factor.Reason,
	}}
}

// LockService is the window's access to the lock, and the only bound
// service that answers while Kleia is locked: Services.Bound gates every
// other one with it. No tool reaches it.
type LockService struct {
	lock     ports.Lock
	settings SettingsStore
}

// NewLockService creates the service; settings gives the interface
// language of the unlock screen.
func NewLockService(lock ports.Lock, settings SettingsStore) *LockService {
	return &LockService{lock: lock, settings: settings}
}

// gate is the gate of the lock this service exposes.
func (s *LockService) gate() Gate {
	if s == nil {
		return LockGate(nil)
	}
	return LockGate(s.lock)
}

// State returns the current state.
func (s *LockService) State() LockStateView {
	st := s.lock.State()
	return LockStateView{Decision: string(st.Decision), Factor: string(st.Factor), Platform: string(st.Platform)}
}

// Language returns the interface language override, as
// PreferencesService.Language does, for the unlock screen.
func (s *LockService) Language() string {
	return s.settings.Current().Language
}

// Decline leaves this Kleia unlocked, once and for all.
func (s *LockService) Decline(ctx context.Context) error {
	return fail(s.lock.Decline(ctx))
}

// SetPassphrase sets the first passphrase and locks.
func (s *LockService) SetPassphrase(ctx context.Context, passphrase string) error {
	return fail(s.lock.SetPassphrase(ctx, passphrase))
}

// Unlock checks the credentials and unlocks.
func (s *LockService) Unlock(ctx context.Context, creds LockCredentialsView) error {
	return fail(s.lock.Unlock(ctx, creds.credentials()))
}

// LockNow locks and cancels the turn in progress.
func (s *LockService) LockNow(ctx context.Context) error {
	return fail(s.lock.LockNow(ctx))
}

// ChangePassphrase replaces the passphrase.
func (s *LockService) ChangePassphrase(ctx context.Context, current LockCredentialsView, next string) error {
	return fail(s.lock.ChangePassphrase(ctx, current.credentials(), next))
}

// Disable turns the lock off.
func (s *LockService) Disable(ctx context.Context, current LockCredentialsView) error {
	return fail(s.lock.Disable(ctx, current.credentials()))
}

// TOTPEnrollmentView is a TOTP secret waiting for its first code: the
// secret to type by hand and its otpauth:// URI for a QR code.
type TOTPEnrollmentView struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// BeginTOTP checks the credentials and starts a TOTP enrollment.
func (s *LockService) BeginTOTP(ctx context.Context, current LockCredentialsView) (TOTPEnrollmentView, error) {
	e, err := s.lock.BeginTOTP(ctx, current.credentials())
	if err != nil {
		return TOTPEnrollmentView{}, fail(err)
	}
	return TOTPEnrollmentView{Secret: e.Secret, URI: e.URI}, nil
}

// ConfirmTOTP enrolls the pending secret with its first code and returns
// the recovery codes, shown once.
func (s *LockService) ConfirmTOTP(ctx context.Context, code string) ([]string, error) {
	codes, err := s.lock.ConfirmTOTP(ctx, code)
	if err != nil {
		return nil, fail(err)
	}
	return codes, nil
}

// BeginPlatform checks the credentials and starts an enrollment of the
// platform authenticator.
func (s *LockService) BeginPlatform(ctx context.Context, current LockCredentialsView) error {
	return fail(s.lock.BeginPlatform(ctx, current.credentials()))
}

// ConfirmPlatform shows the operating-system prompt with reason, the
// localized text the owner reads, enrolls the platform authenticator once
// confirmed, and returns the recovery codes, shown once.
func (s *LockService) ConfirmPlatform(ctx context.Context, reason string) ([]string, error) {
	codes, err := s.lock.ConfirmPlatform(ctx, reason)
	if err != nil {
		return nil, fail(err)
	}
	return codes, nil
}

// ClearFactor checks the credentials and removes the second factor.
func (s *LockService) ClearFactor(ctx context.Context, current LockCredentialsView) error {
	return fail(s.lock.ClearFactor(ctx, current.credentials()))
}
