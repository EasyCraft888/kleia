package lock

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// maxReason is the longest prompt reason, in characters.
const maxReason = 200

// errDeclined is a prompt the owner did not confirm.
var errDeclined = errors.New("lock: platform prompt declined")

// platformMethod is the authenticator the operating system offers now.
func (l *Lock) platformMethod(ctx context.Context) ports.PlatformMethod {
	if l.deps.Platform == nil {
		return ports.PlatformNone
	}
	if m := l.deps.Platform.Method(ctx); m != "" {
		return m
	}
	return ports.PlatformNone
}

// platformUnavailable is the refusal of a platform authenticator this
// machine does not offer, or whose fingers changed.
func platformUnavailable() error {
	return refuse(errcode.LockFactorUnavailable, "os", runtime.GOOS, "method", string(ports.LockFactorPlatform))
}

// promptReason is the reason the operating system shows: trimmed, from 1 to
// maxReason characters of valid UTF-8 with no NUL. The window always sends
// one, so anything else is internal (an empty reason aborts the process on
// macOS).
func promptReason(reason string) (string, error) {
	r := strings.TrimSpace(reason)
	if r == "" || !utf8.ValidString(r) || utf8.RuneCountInString(r) > maxReason || strings.ContainsRune(r, 0) {
		return "", fmt.Errorf("lock: %w", errcode.Wrap(errcode.Internal, errors.New("invalid platform prompt reason")))
	}
	return r, nil
}

// checkPlatform checks a platform answer against rec: an authenticator gone,
// or whose finger set changed, is refused as unavailable without a prompt
// (not an attempt); a declined prompt is wrong. The caller holds op.
func (l *Lock) checkPlatform(ctx context.Context, rec *factorRecord, reason string) (wrong bool, err error) {
	if rec.Method != ports.LockFactorPlatform {
		return true, nil
	}
	r, err := promptReason(reason)
	if err != nil {
		return false, err
	}
	if l.platformMethod(ctx) == ports.PlatformNone || !bytes.Equal(rec.DomainState, l.deps.Platform.DomainState(ctx)) {
		return false, platformUnavailable()
	}
	err = l.prompt(ctx, r)
	if errors.Is(err, errDeclined) {
		return true, nil
	}
	return false, err
}

// prompt shows the operating-system prompt with op released, so that the
// state stays readable and LockNow is never kept waiting by the owner, and
// takes op back before it returns. Any call that takes op meanwhile cancels
// the prompt and voids its answer (errcode.Cancelled). A
// declined prompt is errDeclined; a cancelled one errcode.Cancelled; neither
// is recorded here. The caller holds op and the platform is not none.
func (l *Lock) prompt(ctx context.Context, reason string) error {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l.inflight = cancel
	gen := l.gen
	l.op.Unlock()
	err := l.deps.Platform.Prompt(pctx, reason)
	l.op.Lock()
	if l.gen != gen {
		return refuse(errcode.Cancelled)
	}
	l.inflight = nil
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ports.ErrPlatformDeclined):
		return errDeclined
	case pctx.Err() != nil, errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return refuse(errcode.Cancelled)
	}
	if _, ok := errcode.As(err); ok {
		return fmt.Errorf("lock: %w", err)
	}
	return fmt.Errorf("lock: %w", errcode.Wrap(errcode.Internal, fmt.Errorf("platform prompt: %w", err)))
}

// BeginPlatform checks the credentials and holds an enrollment of the
// platform authenticator pending, replacing any pending enrollment; refused
// when this machine offers none. The enrolled factor is unchanged.
func (l *Lock) BeginPlatform(ctx context.Context, current ports.LockCredentials) error {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	l.pending = nil
	if l.platformMethod(ctx) == ports.PlatformNone {
		return platformUnavailable()
	}
	if err := l.checkCredentials(ctx, current); err != nil {
		return err
	}
	l.pending = &pending{method: ports.LockFactorPlatform}
	return nil
}

// ConfirmPlatform shows the prompt with reason; once the owner confirms it,
// writes the platform factor, bound to the finger set read after the
// prompt, in place of any previous factor with ten new recovery codes, and
// returns those codes, once. A declined prompt is lock.factor_wrong, not
// counted, and keeps the enrollment pending, like a wrong first TOTP code.
func (l *Lock) ConfirmPlatform(ctx context.Context, reason string) ([]string, error) {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return nil, err
	}
	if l.platformMethod(ctx) == ports.PlatformNone {
		return nil, platformUnavailable()
	}
	if l.pending == nil || l.pending.method != ports.LockFactorPlatform {
		return nil, refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorPlatform))
	}
	r, err := promptReason(reason)
	if err != nil {
		return nil, err
	}
	if err := l.prompt(ctx, r); err != nil {
		if errors.Is(err, errDeclined) {
			return nil, refuse(errcode.LockFactorWrong)
		}
		return nil, err
	}
	codes, hashes, err := newHashedRecovery(l.deps.Rand)
	if err != nil {
		return nil, err
	}
	rec := factorRecord{Method: ports.LockFactorPlatform, DomainState: l.deps.Platform.DomainState(ctx), Recovery: hashes}
	if err := l.writeFactor(ctx, rec); err != nil {
		return nil, err
	}
	l.pending, l.lastStep = nil, 0
	return codes, nil
}
