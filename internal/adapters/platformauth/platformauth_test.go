package platformauth

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"testing"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// outcome names what an answer of the operating system becomes.
func outcome(err error) string {
	if err == nil {
		return "confirmed"
	}
	if errors.Is(err, ports.ErrPlatformDeclined) {
		return "declined"
	}
	if errors.Is(err, context.Canceled) {
		return "ctx"
	}
	if coded, ok := errcode.As(err); ok {
		if coded.Code == errcode.LockFactorUnavailable &&
			(coded.Params["os"] != runtime.GOOS || coded.Params["method"] != "platform") {
			return "bad params"
		}
		return string(coded.Code)
	}
	return "error"
}

func TestFromLAError(t *testing.T) {
	live := context.Background()
	done, cancel := context.WithCancel(live)
	cancel()
	cases := []struct {
		ctx  context.Context
		code int
		want string
	}{
		{live, laOK, "confirmed"},
		{live, laAuthenticationFailed, "declined"},
		{live, laUserCancel, "declined"},
		{live, laUserFallback, "declined"},
		{live, laBiometryLockout, "declined"},
		{live, laSystemCancel, "cancelled"},
		{live, laAppCancel, "cancelled"},
		{done, laAppCancel, "ctx"},
		{live, laInvalidContext, "cancelled"},
		{live, laPasscodeNotSet, "lock.factor_unavailable"},
		{live, laBiometryNotAvailable, "lock.factor_unavailable"},
		{live, laBiometryNotEnrolled, "lock.factor_unavailable"},
		{live, laBiometryNotPaired, "lock.factor_unavailable"},
		{live, laBiometryDisconnected, "lock.factor_unavailable"},
		{live, laNotInteractive, "lock.factor_unavailable"},
		{live, -11, "error"},
	}
	for _, c := range cases {
		if got := outcome(fromLAError(c.ctx, c.code)); got != c.want {
			t.Errorf("LAError %d: %s, expected %s", c.code, got, c.want)
		}
	}
}

func TestFromConsentResult(t *testing.T) {
	cases := map[int32]string{
		consentVerified:         "confirmed",
		consentCanceled:         "declined",
		consentRetriesExhausted: "declined",
		consentDeviceNotPresent: "lock.factor_unavailable",
		consentNotConfigured:    "lock.factor_unavailable",
		consentDisabledByPolicy: "lock.factor_unavailable",
		consentDeviceBusy:       "lock.factor_unavailable",
		7:                       "error",
	}
	for result, want := range cases {
		if got := outcome(fromConsentResult(result)); got != want {
			t.Errorf("result %d: %s, expected %s", result, got, want)
		}
	}
	if fromAvailability(0) != ports.PlatformWindowsHello {
		t.Error("Available is not Windows Hello")
	}
	for _, a := range []int32{1, 2, 3, 4} {
		if fromAvailability(a) != ports.PlatformNone {
			t.Errorf("availability %d offers Windows Hello", a)
		}
	}
}

func TestFromAsyncStatus(t *testing.T) {
	live := context.Background()
	done, cancel := context.WithCancel(live)
	cancel()
	cases := []struct {
		ctx    context.Context
		status uint32
		want   string
	}{
		{live, asyncCompleted, "confirmed"},
		{live, asyncCanceled, "cancelled"},
		{done, asyncCanceled, "ctx"},
		{live, asyncError, "error"},
		{live, asyncStarted, "error"},
	}
	for _, c := range cases {
		if got := outcome(fromAsyncStatus(c.ctx, c.status, 0x80070005)); got != c.want {
			t.Errorf("status %d: %s, expected %s", c.status, got, c.want)
		}
	}
	if err := fromAsyncStatus(live, asyncError, 0x80070005); err.Error() != "platformauth: WinRT operation failed: HRESULT 0x80070005" {
		t.Errorf("error text %q", err)
	}
}

func (g guid) String() string {
	return fmt.Sprintf("%08X-%04X-%04X-%X-%X", g.Data1, g.Data2, g.Data3, g.Data4[:2], g.Data4[2:])
}

// TestParameterizedInterfaceIDs checks the WinRT algorithm against ids the
// Windows SDK headers publish.
func TestParameterizedInterfaceIDs(t *testing.T) {
	cases := map[string]string{
		asyncOperationSignature("b1"):     "CDB5EFB3-5788-509D-9BE1-71CCB8A3362A",
		asyncOperationSignature("string"): "3E1FE603-F897-5263-B328-0806426B8A79",
	}
	for signature, want := range cases {
		if got := pinterfaceID(signature).String(); got != want {
			t.Errorf("%s: %s, expected %s", signature, got, want)
		}
	}
	if got := consentResultOperation.String(); got != "FD596FFD-2318-558F-9DBE-D21DF43764A5" {
		t.Errorf("IAsyncOperation<UserConsentVerificationResult> %s", got)
	}
}

func TestADoneContextAsksNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	asked := false
	a := New(func() uintptr { asked = true; return 0 })
	if a.Method(ctx) != ports.PlatformNone || a.DomainState(ctx) != nil {
		t.Error("a done context asked the operating system")
	}
	if err := a.Prompt(ctx, "Unlock Kleia"); !errors.Is(err, context.Canceled) || asked {
		t.Errorf("prompt: %v, window asked %v", err, asked)
	}
}

// TestTheOperatingSystemIsAskedWithoutPrompting asks the authenticator of
// the machine running the tests, never prompting: whatever it offers, the
// answers agree. A prompt on a machine offering none is unavailable.
func TestTheOperatingSystemIsAskedWithoutPrompting(t *testing.T) {
	ctx := context.Background()
	a := New(nil)
	method := a.Method(ctx)
	switch runtime.GOOS {
	case "darwin":
		if method != ports.PlatformNone && method != ports.PlatformTouchID {
			t.Fatalf("method %q", method)
		}
	case "windows":
		if method != ports.PlatformNone && method != ports.PlatformWindowsHello {
			t.Fatalf("method %q", method)
		}
		if a.DomainState(ctx) != nil {
			t.Error("Windows has a domain state")
		}
	default:
		if method != ports.PlatformNone || a.DomainState(ctx) != nil {
			t.Fatalf("method %q", method)
		}
	}
	if method == ports.PlatformNone && runtime.GOOS != "windows" {
		if got := outcome(a.Prompt(ctx, "Unlock Kleia")); got != "lock.factor_unavailable" {
			t.Errorf("a prompt with no authenticator: %s", got)
		}
	}
}
