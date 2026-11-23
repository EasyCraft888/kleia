//go:build windows

package platformauth

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"

	"github.com/easycraft/kleia/internal/ports"
)

// Windows Hello through WinRT's UserConsentVerifier, in pure Go (Windows
// builds with CGO_ENABLED=0): the activation factory through go-ole, the
// interfaces called by their vtable slots.

const (
	verifierClass = "Windows.Security.Credentials.UI.UserConsentVerifier"
	// roInitMultithreaded is RO_INIT_MULTITHREADED: the calls are made off
	// the UI thread, in the multithreaded apartment.
	roInitMultithreaded = 1
	// sFalse is S_FALSE: the apartment was already initialized.
	sFalse = 1
	// availabilityLimit bounds CheckAvailabilityAsync: past it, Windows Hello
	// is reported none.
	availabilityLimit = 2 * time.Second
	// pollEvery is how often an asynchronous operation is polled.
	pollEvery = 50 * time.Millisecond
)

// The vtable slots called: IUnknown (0-2), IInspectable (3-5), then each
// interface's own methods.
const (
	slotQueryInterface = 0
	slotRelease        = 2
	// IUserConsentVerifierStatics.CheckAvailabilityAsync.
	slotCheckAvailability = 6
	// IUserConsentVerifierInterop.RequestVerificationForWindowAsync.
	slotRequestForWindow = 6
	// IAsyncInfo.
	slotStatus    = 7
	slotErrorCode = 8
	slotCancel    = 9
	slotClose     = 10
	// IAsyncOperation<T>.GetResults.
	slotGetResults = 8
)

var (
	iidStatics   = ole.NewGUID("{AF4F3F91-564C-4DDC-B8B5-973447627C65}")
	iidInterop   = ole.NewGUID("{39E050C3-4E74-441A-8DC0-B81104DF949C}")
	iidAsyncInfo = ole.NewGUID("{00000036-0000-0000-C000-000000000046}")
	iidConsentOp = &ole.GUID{
		Data1: consentResultOperation.Data1, Data2: consentResultOperation.Data2,
		Data3: consentResultOperation.Data3, Data4: consentResultOperation.Data4,
	}
)

// comObject is a COM interface pointer: its first word is its vtable.
type comObject struct {
	vtbl *[16]uintptr
}

func failed(hr uintptr) bool { return int32(hr) < 0 } //nolint:gosec // an HRESULT is a signed 32-bit value.

func hresultError(call string, hr uintptr) error {
	return fmt.Errorf("platformauth: %s: HRESULT 0x%08X", call, uint32(hr)) //nolint:gosec // see failed.
}

// call0 calls a slot with no argument.
func (o *comObject) call0(slot int) uintptr {
	hr, _, _ := syscall.SyscallN(o.vtbl[slot], uintptr(unsafe.Pointer(o))) //nolint:gosec // a COM call through the vtable, the only way to WinRT without cgo.
	return hr
}

// call1 calls a slot with one pointer argument.
func (o *comObject) call1(slot int, arg unsafe.Pointer) uintptr {
	hr, _, _ := syscall.SyscallN(o.vtbl[slot], uintptr(unsafe.Pointer(o)), uintptr(arg)) //nolint:gosec // a COM call through the vtable, the only way to WinRT without cgo.
	return hr
}

// call2 calls a slot with two pointer arguments.
func (o *comObject) call2(slot int, arg1, arg2 unsafe.Pointer) uintptr {
	hr, _, _ := syscall.SyscallN(o.vtbl[slot], uintptr(unsafe.Pointer(o)), uintptr(arg1), uintptr(arg2)) //nolint:gosec // a COM call through the vtable, the only way to WinRT without cgo.
	return hr
}

func (o *comObject) release() { o.call0(slotRelease) }

// onWinRTThread runs fn on a thread of its own, in the multithreaded
// apartment. The thread is never unlocked: it ends with its goroutine, and
// its apartment with it.
func onWinRTThread(fn func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := ole.RoInitialize(roInitMultithreaded); err != nil {
			var oe *ole.OleError
			if !errors.As(err, &oe) || oe.Code() != sFalse {
				done <- fmt.Errorf("platformauth: RoInitialize: %w", err)
				return
			}
		}
		defer ole.CoUninitialize()
		done <- fn()
	}()
	return <-done
}

// factory returns the activation factory of UserConsentVerifier as iid.
func factory(iid *ole.GUID) (*comObject, error) {
	ins, err := ole.RoGetActivationFactory(verifierClass, iid)
	if err != nil {
		return nil, fmt.Errorf("platformauth: activation factory: %w", err)
	}
	return (*comObject)(unsafe.Pointer(ins)), nil //nolint:gosec // the factory is a COM interface pointer.
}

// await polls op until it finishes and returns its result, an enum; ctx
// done cancels the operation.
func await(ctx context.Context, op *comObject) (int32, error) {
	var info *comObject
	if hr := op.call2(slotQueryInterface, unsafe.Pointer(iidAsyncInfo), unsafe.Pointer(&info)); failed(hr) { //nolint:gosec // a COM out-parameter.
		return 0, hresultError("IAsyncInfo", hr)
	}
	defer info.release()
	defer info.call0(slotClose)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		var status uint32
		if hr := info.call1(slotStatus, unsafe.Pointer(&status)); failed(hr) { //nolint:gosec // a COM out-parameter.
			return 0, hresultError("IAsyncInfo.Status", hr)
		}
		if status != asyncStarted {
			var code uint32
			if status == asyncError {
				info.call1(slotErrorCode, unsafe.Pointer(&code)) //nolint:gosec // a COM out-parameter.
			}
			if err := fromAsyncStatus(ctx, status, code); err != nil {
				return 0, err
			}
			var result int32
			if hr := op.call1(slotGetResults, unsafe.Pointer(&result)); failed(hr) { //nolint:gosec // a COM out-parameter.
				return 0, hresultError("GetResults", hr)
			}
			return result, nil
		}
		select {
		case <-ctx.Done():
			info.call0(slotCancel)
			return 0, fmt.Errorf("platformauth: %w", ctx.Err())
		case <-tick.C:
		}
	}
}

// osMethod asks CheckAvailabilityAsync, within availabilityLimit.
func osMethod(ctx context.Context) ports.PlatformMethod {
	method := ports.PlatformNone
	_ = onWinRTThread(func() error {
		ctx, cancel := context.WithTimeout(ctx, availabilityLimit)
		defer cancel()
		statics, err := factory(iidStatics)
		if err != nil {
			return err
		}
		defer statics.release()
		var op *comObject
		if hr := statics.call1(slotCheckAvailability, unsafe.Pointer(&op)); failed(hr) { //nolint:gosec // a COM out-parameter.
			return hresultError("CheckAvailabilityAsync", hr)
		}
		defer op.release()
		availability, err := await(ctx, op)
		if err != nil {
			return err
		}
		method = fromAvailability(availability)
		return nil
	})
	return method
}

// osDomainState: Windows Hello exposes no enrolled set.
func osDomainState(context.Context) []byte { return nil }

// osPrompt shows the Windows Hello dialog over window, as Windows offers it
// (PIN included).
func osPrompt(ctx context.Context, window uintptr, reason string) error {
	if window == 0 {
		return errors.New("platformauth: no window to attach the Windows Hello dialog to")
	}
	return onWinRTThread(func() error {
		interop, err := factory(iidInterop)
		if err != nil {
			return err
		}
		defer interop.release()
		message, err := ole.NewHString(reason)
		if err != nil {
			return fmt.Errorf("platformauth: reason: %w", err)
		}
		defer func() { _ = ole.DeleteHString(message) }()
		var op *comObject
		hr, _, _ := syscall.SyscallN(interop.vtbl[slotRequestForWindow], uintptr(unsafe.Pointer(interop)), //nolint:gosec // a COM call through the vtable.
			window, uintptr(message), uintptr(unsafe.Pointer(iidConsentOp)), uintptr(unsafe.Pointer(&op))) //nolint:gosec // a COM out-parameter.
		if failed(hr) {
			return hresultError("RequestVerificationForWindowAsync", hr)
		}
		defer op.release()
		result, err := await(ctx, op)
		if err != nil {
			return err
		}
		return fromConsentResult(result)
	})
}
