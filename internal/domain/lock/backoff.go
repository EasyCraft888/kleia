package lock

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// The backoff of ADR 0042: 1 s after the first wrong attempt, doubling,
// capped at 60 s.
const (
	firstDelay = time.Second
	maxDelay   = time.Minute
	// capFailures is a count of failures whose delay is the cap.
	capFailures = 7
)

// attempts is the record kept under lock/attempts:
// "<failures>:<not_before_unix_ms>".
type attempts struct {
	failures  int
	notBefore time.Time
}

func (a attempts) String() string {
	return strconv.Itoa(a.failures) + ":" + strconv.FormatInt(a.notBefore.UnixMilli(), 10)
}

func parseAttempts(s string) (attempts, bool) {
	n, ms, ok := strings.Cut(s, ":")
	if !ok {
		return attempts{}, false
	}
	failures, err := strconv.Atoi(n)
	if err != nil || failures < 1 {
		return attempts{}, false
	}
	at, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return attempts{}, false
	}
	return attempts{failures: failures, notBefore: time.UnixMilli(at)}, true
}

// delayAfter is the delay after the given number of consecutive failures.
func delayAfter(failures int) time.Duration {
	d := firstDelay
	for i := 1; i < failures && d < maxDelay; i++ {
		d *= 2
	}
	return min(d, maxDelay)
}

// readAttempts reads the record; none is zero attempts. A record that
// cannot be read is replaced by one at the cap, so that it delays the next
// attempt by 60 s once, never for ever.
func (l *Lock) readAttempts(ctx context.Context) (attempts, bool, error) {
	raw, err := l.deps.Keychain.Get(ctx, ports.LockAttemptsRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		return attempts{}, false, nil
	}
	if err != nil {
		return attempts{}, false, unavailable(err)
	}
	a, ok := parseAttempts(raw)
	if !ok {
		a = attempts{failures: capFailures, notBefore: l.deps.Now().Add(maxDelay)}
		if err := l.deps.Keychain.Put(ctx, ports.LockAttemptsRef, a.String()); err != nil {
			return attempts{}, true, unavailable(err)
		}
	}
	return a, true, nil
}

// wait refuses an attempt inside the delay with lock.backoff{wait_ms}.
func (l *Lock) wait(a attempts) error {
	wait := min(a.notBefore.Sub(l.deps.Now()), maxDelay)
	if wait <= 0 {
		return nil
	}
	return refuse(errcode.LockBackoff, "wait_ms", strconv.FormatInt(wait.Milliseconds(), 10))
}

// fail records one more wrong attempt.
func (l *Lock) fail(ctx context.Context, a attempts) error {
	a.failures = min(a.failures+1, capFailures)
	a.notBefore = l.deps.Now().Add(delayAfter(a.failures))
	if err := l.deps.Keychain.Put(ctx, ports.LockAttemptsRef, a.String()); err != nil {
		return unavailable(err)
	}
	return nil
}

// refuse is a refusal with its code, for the window.
func refuse(code errcode.Code, params ...string) error {
	return fmt.Errorf("lock: %w", errcode.New(code, params...))
}

func unavailable(err error) error {
	return fmt.Errorf("lock: %w", errcode.Wrap(errcode.SettingsKeychainUnavailable, fmt.Errorf("keychain: %w", err)))
}
