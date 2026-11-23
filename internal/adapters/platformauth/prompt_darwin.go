//go:build darwin && cgo

package platformauth

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework LocalAuthentication -framework Foundation
#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#include <stdlib.h>
#include <string.h>

static void *kleia_la_new(void) {
	return (void *)[[LAContext alloc] init];
}

static void kleia_la_free(void *c) {
	[(LAContext *)c release];
}

static void kleia_la_invalidate(void *c) {
	[(LAContext *)c invalidate];
}

// kleia_la_state copies the finger set the context last evaluated, if any;
// the caller frees *state. evaluatedPolicyDomainState is deprecated from
// macOS 15, where it still answers: ADR 0042 binds the factor to it.
static void kleia_la_state(LAContext *c, void **state, int *length) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	NSData *d = c.evaluatedPolicyDomainState;
#pragma clang diagnostic pop
	*state = NULL;
	*length = 0;
	if (d != nil && d.length > 0) {
		*state = malloc(d.length);
		memcpy(*state, d.bytes, d.length);
		*length = (int)d.length;
	}
}

// kleia_la_can returns 0 when Touch ID can be evaluated, the LAError code
// otherwise, and the finger set in *state.
static int kleia_la_can(void **state, int *length) {
	@autoreleasepool {
		LAContext *c = [[LAContext alloc] init];
		NSError *err = nil;
		int code = 0;
		*state = NULL;
		*length = 0;
		if (![c canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics error:&err]) {
			code = err != nil ? (int)err.code : (int)LAErrorBiometryNotAvailable;
		} else {
			kleia_la_state(c, state, length);
		}
		[c release];
		return code;
	}
}

// kleia_la_evaluate shows the Touch ID prompt, biometrics only with no
// password fallback, and waits for its answer on this thread (never the
// main queue): 0 when confirmed, the LAError code otherwise.
static int kleia_la_evaluate(void *ctx, const char *reason) {
	@autoreleasepool {
		LAContext *c = (LAContext *)ctx;
		NSString *r = [NSString stringWithUTF8String:reason];
		if (r == nil || r.length == 0) {
			return 1;
		}
		c.localizedFallbackTitle = @"";
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		__block int code = 0;
		[c evaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics
		  localizedReason:r
		            reply:^(BOOL ok, NSError *err) {
			code = ok ? 0 : (err != nil ? (int)err.code : (int)LAErrorAuthenticationFailed);
			dispatch_semaphore_signal(done);
		}];
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
		dispatch_release(done);
		return code;
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"unsafe"

	"github.com/easycraft/kleia/internal/ports"
)

// errNoReason is a reason LocalAuthentication could not be given.
var errNoReason = errors.New("platformauth: empty prompt reason")

// probe asks LocalAuthentication whether Touch ID is set up, and its finger
// set.
func probe() (bool, []byte) {
	var state unsafe.Pointer
	var length C.int
	code := C.kleia_la_can(&state, &length) //nolint:gocritic // cgo's generated pointer check compares a value with itself.
	if state == nil {
		return code == 0, nil
	}
	defer C.free(state)
	return code == 0, C.GoBytes(state, length)
}

func osMethod(context.Context) ports.PlatformMethod {
	if ok, _ := probe(); ok {
		return ports.PlatformTouchID
	}
	return ports.PlatformNone
}

func osDomainState(context.Context) []byte {
	_, state := probe()
	return state
}

// osPrompt shows the prompt; ctx done invalidates the context, which
// dismisses it.
func osPrompt(ctx context.Context, _ uintptr, reason string) error {
	la := C.kleia_la_new()
	defer C.kleia_la_free(la)
	creason := C.CString(reason)
	defer C.free(unsafe.Pointer(creason))
	finished := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		select {
		case <-ctx.Done():
			C.kleia_la_invalidate(la)
		case <-finished:
		}
	}()
	code := C.kleia_la_evaluate(la, creason)
	close(finished)
	<-watched
	if code == laNoReason {
		return errNoReason
	}
	return fromLAError(ctx, int(code))
}
