// Package platformauth is the platform authenticator of this operating
// system (ADR 0042), ports.PlatformAuthenticator: Touch ID through
// LocalAuthentication on macOS (cgo, prompt_darwin.go), Windows Hello
// through UserConsentVerifier on Windows (go-ole, prompt_windows.go), none
// elsewhere (prompt_other.go). The OS files are thin: the handling of the
// context and the mapping of the operating system's answers are here,
// tested on every OS.
package platformauth

import (
	"context"
	"crypto/sha1" //nolint:gosec // the WinRT algorithm of parameterized interface ids is SHA-1 (UUID version 5); nothing is secret.
	"encoding/binary"
	"fmt"
	"runtime"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.PlatformAuthenticator = (*Authenticator)(nil)

// Authenticator asks the operating system on every call; it stores nothing.
type Authenticator struct {
	window func() uintptr
}

// New returns the authenticator of this operating system. window returns
// the native handle of Kleia's main window (the HWND the Windows Hello
// dialog is attached to), or 0 before the window exists; nil: none.
func New(window func() uintptr) *Authenticator {
	return &Authenticator{window: window}
}

// Method is the authenticator the operating system offers now.
func (a *Authenticator) Method(ctx context.Context) ports.PlatformMethod {
	if ctx.Err() != nil {
		return ports.PlatformNone
	}
	return osMethod(ctx)
}

// DomainState is Touch ID's finger set, nil on Windows.
func (a *Authenticator) DomainState(ctx context.Context) []byte {
	if ctx.Err() != nil {
		return nil
	}
	return osDomainState(ctx)
}

// Prompt shows the operating-system prompt with reason; ctx done cancels it.
func (a *Authenticator) Prompt(ctx context.Context, reason string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("platformauth: %w", err)
	}
	var window uintptr
	if a.window != nil {
		window = a.window()
	}
	return osPrompt(ctx, window, reason)
}

// unavailable is the refusal of an authenticator this machine does not
// offer.
func unavailable() error {
	return fmt.Errorf("platformauth: %w",
		errcode.New(errcode.LockFactorUnavailable, "os", runtime.GOOS, "method", string(ports.LockFactorPlatform)))
}

// cancelled is a prompt stopped by Kleia or the system, not by the owner:
// ctx's error when ctx is done.
func cancelled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("platformauth: %w", err)
	}
	return fmt.Errorf("platformauth: %w", errcode.New(errcode.Cancelled))
}

// The answers of LocalAuthentication (LAError), and laNoReason, ours, for a
// reason that did not reach it.
const (
	laOK                   = 0
	laNoReason             = 1
	laAuthenticationFailed = -1
	laUserCancel           = -2
	laUserFallback         = -3
	laSystemCancel         = -4
	laPasscodeNotSet       = -5
	laBiometryNotAvailable = -6
	laBiometryNotEnrolled  = -7
	laBiometryLockout      = -8
	laAppCancel            = -9
	laInvalidContext       = -10
	laBiometryNotPaired    = -12
	laBiometryDisconnected = -13
	laNotInteractive       = -1004
)

// fromLAError maps the answer of LocalAuthentication: a failed match, a
// cancel or a lockout is declined; a cancel by Kleia or the system is
// cancelled; no biometry is unavailable.
func fromLAError(ctx context.Context, code int) error {
	switch code {
	case laOK:
		return nil
	case laAuthenticationFailed, laUserCancel, laUserFallback, laBiometryLockout:
		return ports.ErrPlatformDeclined
	case laSystemCancel, laAppCancel, laInvalidContext:
		return cancelled(ctx)
	case laPasscodeNotSet, laBiometryNotAvailable, laBiometryNotEnrolled, laBiometryNotPaired,
		laBiometryDisconnected, laNotInteractive:
		return unavailable()
	}
	return fmt.Errorf("platformauth: LocalAuthentication error %d", code)
}

// The answers of UserConsentVerifier (UserConsentVerificationResult).
const (
	consentVerified         = 0
	consentDeviceNotPresent = 1
	consentNotConfigured    = 2
	consentDisabledByPolicy = 3
	consentDeviceBusy       = 4
	consentRetriesExhausted = 5
	consentCanceled         = 6
)

// fromConsentResult maps the answer of Windows Hello: the owner's cancel or
// too many retries is declined; a device missing, busy, not set up or
// disabled is unavailable.
func fromConsentResult(result int32) error {
	switch result {
	case consentVerified:
		return nil
	case consentRetriesExhausted, consentCanceled:
		return ports.ErrPlatformDeclined
	case consentDeviceNotPresent, consentNotConfigured, consentDisabledByPolicy, consentDeviceBusy:
		return unavailable()
	}
	return fmt.Errorf("platformauth: UserConsentVerifier result %d", result)
}

// fromAvailability maps UserConsentVerifierAvailability: only Available (0)
// offers Windows Hello.
func fromAvailability(availability int32) ports.PlatformMethod {
	if availability == 0 {
		return ports.PlatformWindowsHello
	}
	return ports.PlatformNone
}

// The status of a WinRT asynchronous operation (AsyncStatus).
const (
	asyncStarted   = 0
	asyncCompleted = 1
	asyncCanceled  = 2
	asyncError     = 3
)

// fromAsyncStatus maps the status of a finished operation; errorCode is its
// HRESULT when it failed.
func fromAsyncStatus(ctx context.Context, status, errorCode uint32) error {
	switch status {
	case asyncCompleted:
		return nil
	case asyncCanceled:
		return cancelled(ctx)
	case asyncError:
		return fmt.Errorf("platformauth: WinRT operation failed: HRESULT 0x%08X", errorCode)
	}
	return fmt.Errorf("platformauth: WinRT operation in status %d", status)
}

// guid has the layout of a Windows GUID.
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// pinterfaceNamespace is the namespace of the WinRT parameterized interface
// ids.
var pinterfaceNamespace = [16]byte{
	0x11, 0xf4, 0x7a, 0xd5, 0x7b, 0x73, 0x42, 0xc0, 0xab, 0xae, 0x87, 0x8b, 0x1e, 0x16, 0xad, 0xee,
}

// pinterfaceID is the interface id of a WinRT parameterized interface from
// its type signature: a UUID version 5 (SHA-1) in pinterfaceNamespace.
func pinterfaceID(signature string) guid {
	h := sha1.New() //nolint:gosec // see the import.
	h.Write(pinterfaceNamespace[:])
	h.Write([]byte(signature))
	sum := h.Sum(nil)
	sum[6] = sum[6]&0x0f | 0x50
	sum[8] = sum[8]&0x3f | 0x80
	g := guid{
		Data1: binary.BigEndian.Uint32(sum[0:4]),
		Data2: binary.BigEndian.Uint16(sum[4:6]),
		Data3: binary.BigEndian.Uint16(sum[6:8]),
	}
	copy(g.Data4[:], sum[8:16])
	return g
}

// asyncOperationSignature is the signature of IAsyncOperation<T>.
func asyncOperationSignature(t string) string {
	return "pinterface({9fc2b0bb-e446-44e2-aa61-9cab8f636af2};" + t + ")"
}

// consentResultOperation is the id of
// IAsyncOperation<UserConsentVerificationResult>, the interface
// RequestVerificationForWindowAsync is asked for.
var consentResultOperation = pinterfaceID(asyncOperationSignature(
	"enum(Windows.Security.Credentials.UI.UserConsentVerificationResult;i4)"))
