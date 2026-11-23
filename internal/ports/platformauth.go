package ports

import (
	"context"
	"errors"
)

// PlatformAuthenticator is the authenticator of this operating system
// (ADR 0042): Touch ID on macOS, Windows Hello on Windows, none elsewhere.
// It asks the OS user and reports the answer; Kleia keeps no biometric
// template. Every call asks the operating system again: nothing is stored.
type PlatformAuthenticator interface {
	// Method is the authenticator this machine offers now; PlatformNone when
	// it offers none (Linux, no Touch ID set up, Windows Hello off).
	Method(ctx context.Context) PlatformMethod
	// DomainState is the opaque state of the enrolled biometrics (Touch ID's
	// finger set); nil when the operating system has none (Windows) or does
	// not answer. A change means the fingers enrolled have changed.
	DomainState(ctx context.Context) []byte
	// Prompt shows the operating-system prompt with reason, the localized
	// text the owner reads, and returns nil once the owner is verified.
	// A cancelled prompt, a failed match or a lockout is ErrPlatformDeclined;
	// a ctx done cancels the prompt and returns ctx's error; an authenticator
	// gone is lock.factor_unavailable{os, method}.
	Prompt(ctx context.Context, reason string) error
}

// ErrPlatformDeclined is a prompt the owner did not confirm: cancelled, a
// failed match, or a lockout.
var ErrPlatformDeclined = errors.New("platform authenticator: declined")
