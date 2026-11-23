package lock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// factorRecord is the second factor, kept as one JSON record under
// lock/factor (ADR 0042): its method, its secret (TOTP) or the finger set
// the platform prompt was answered with (Touch ID), and the hashes of the
// unused recovery codes. No record: no factor.
type factorRecord struct {
	Method      ports.LockFactor `json:"method"`
	Secret      string           `json:"secret,omitempty"`
	DomainState []byte           `json:"domain_state,omitempty"`
	Recovery    []string         `json:"recovery"`
}

// errMalformedFactor is a lock/factor record Kleia cannot read.
var errMalformedFactor = errors.New("lock: malformed factor record")

// pending is an enrollment begun and not confirmed yet, in memory only.
type pending struct {
	method ports.LockFactor
	// secret is the TOTP secret waiting for its first code.
	secret string
}

// readFactor reads the record; nil when there is none. A record that does
// not parse is errMalformedFactor.
func (l *Lock) readFactor(ctx context.Context) (*factorRecord, error) {
	raw, err := l.deps.Keychain.Get(ctx, ports.LockFactorRef)
	if errors.Is(err, ports.ErrSecretNotFound) {
		l.setFactor(ports.LockFactorNone)
		return nil, nil
	}
	if err != nil {
		return nil, unavailable(err)
	}
	var rec factorRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil ||
		(rec.Method != ports.LockFactorTOTP && rec.Method != ports.LockFactorPlatform) {
		l.setFactor(ports.LockFactorNone)
		return nil, errMalformedFactor
	}
	l.setFactor(rec.Method)
	return &rec, nil
}

// writeFactor writes the record in one put.
func (l *Lock) writeFactor(ctx context.Context, rec factorRecord) error {
	if rec.Recovery == nil {
		rec.Recovery = []string{}
	}
	raw, err := json.Marshal(rec) //nolint:gosec // the record is written to the system keychain only, the secret is what it must hold (ADR 0042).
	if err != nil {
		return fmt.Errorf("lock: %w", errcode.Wrap(errcode.Internal, err))
	}
	if err := l.deps.Keychain.Put(ctx, ports.LockFactorRef, string(raw)); err != nil {
		return unavailable(err)
	}
	l.setFactor(rec.Method)
	return nil
}

func (l *Lock) setFactor(f ports.LockFactor) { l.factorNow.Store(&f) }

// checkFactor checks the answer for the enrolled factor, if any: a TOTP
// code of a step not accepted yet, a recovery code, removed from the record
// before the check succeeds, or a confirmed platform prompt. It reports
// whether the answer is wrong; an error is not an attempt.
func (l *Lock) checkFactor(ctx context.Context, answer ports.FactorAnswer) (wrong bool, err error) {
	rec, err := l.readFactor(ctx)
	if errors.Is(err, errMalformedFactor) {
		// Fail closed: a record Kleia cannot read accepts no answer.
		return true, nil
	}
	if err != nil || rec == nil {
		return false, err
	}
	switch answer.Kind {
	case ports.FactorTOTP:
		if rec.Method != ports.LockFactorTOTP {
			return true, nil
		}
		step, ok := verifyTOTP(rec.Secret, answer.Code, l.deps.Now(), l.lastStep)
		if !ok {
			return true, nil
		}
		l.lastStep = step
		return false, nil
	case ports.FactorRecovery:
		i := matchRecovery(rec.Recovery, answer.Code)
		if i < 0 {
			return true, nil
		}
		rec.Recovery = slices.Delete(rec.Recovery, i, i+1)
		return false, l.writeFactor(ctx, *rec)
	case ports.FactorPlatform:
		return l.checkPlatform(ctx, rec, answer.Reason)
	default:
		return true, nil
	}
}

// BeginTOTP checks the credentials and holds a new TOTP secret pending,
// replacing any pending enrollment. The enrolled factor is unchanged.
func (l *Lock) BeginTOTP(ctx context.Context, current ports.LockCredentials) (ports.TOTPEnrollment, error) {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return ports.TOTPEnrollment{}, err
	}
	l.pending = nil
	if err := l.checkCredentials(ctx, current); err != nil {
		return ports.TOTPEnrollment{}, err
	}
	secret, err := newTOTPSecret(l.deps.Rand)
	if err != nil {
		return ports.TOTPEnrollment{}, err
	}
	l.pending = &pending{method: ports.LockFactorTOTP, secret: secret}
	return ports.TOTPEnrollment{Secret: secret, URI: totpURI(secret)}, nil
}

// ConfirmTOTP checks the first code of the pending secret, writes it in
// place of any previous factor with ten new recovery codes, and returns
// those codes, once. A wrong code keeps the enrollment pending.
func (l *Lock) ConfirmTOTP(ctx context.Context, code string) ([]string, error) {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return nil, err
	}
	if l.pending == nil || l.pending.method != ports.LockFactorTOTP {
		return nil, refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorTOTP))
	}
	step, ok := verifyTOTP(l.pending.secret, code, l.deps.Now(), 0)
	if !ok {
		return nil, refuse(errcode.LockFactorWrong)
	}
	codes, hashes, err := newHashedRecovery(l.deps.Rand)
	if err != nil {
		return nil, err
	}
	rec := factorRecord{Method: ports.LockFactorTOTP, Secret: l.pending.secret, Recovery: hashes}
	if err := l.writeFactor(ctx, rec); err != nil {
		return nil, err
	}
	l.pending, l.lastStep = nil, step
	return codes, nil
}

// ClearFactor checks the credentials, then removes the factor and its
// recovery codes; the passphrase stays.
func (l *Lock) ClearFactor(ctx context.Context, current ports.LockCredentials) error {
	l.acquire()
	defer l.op.Unlock()
	if err := l.unlocked(); err != nil {
		return err
	}
	l.pending = nil
	if rec, err := l.readFactor(ctx); err == nil && rec == nil {
		return refuse(errcode.LockNotEnrolled, "method", string(ports.LockFactorNone))
	} else if err != nil && !errors.Is(err, errMalformedFactor) {
		return err
	}
	if err := l.checkCredentials(ctx, current); err != nil {
		return err
	}
	if err := l.deps.Keychain.Delete(ctx, ports.LockFactorRef); err != nil {
		return unavailable(err)
	}
	l.setFactor(ports.LockFactorNone)
	l.lastStep = 0
	return nil
}
