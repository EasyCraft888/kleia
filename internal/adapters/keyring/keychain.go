package keyring

import (
	"context"
	"errors"
	"fmt"
	"strings"

	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Keychain = (*Keychain)(nil)

// Keychain implements ports.Keychain for the lock's secrets (ADR 0042): the
// operating system's keychain only, never an environment variable, so that
// whoever launches Kleia cannot inject a verifier. It refuses every ref
// outside lock/.
type Keychain struct{}

// NewKeychain returns the lock's keychain.
func NewKeychain() *Keychain { return &Keychain{} }

func checkLock(ref ports.SecretRef) error {
	if !ref.Valid() || !strings.HasPrefix(string(ref), lockPrefix) {
		return fmt.Errorf("keyring: %q is not a lock reference", ref)
	}
	return nil
}

// Get reads ref; a missing one wraps ports.ErrSecretNotFound.
func (k *Keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if err := checkLock(ref); err != nil {
		return "", err
	}
	value, err := gokeyring.Get(Service, string(ref))
	if errors.Is(err, gokeyring.ErrNotFound) {
		return "", fmt.Errorf("keyring: %s: %w", ref, ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("keyring: %s: keychain unavailable: %w", ref, err)
	}
	return value, nil
}

// Put stores value under ref. The error never holds the value.
func (k *Keychain) Put(_ context.Context, ref ports.SecretRef, value string) error {
	if err := checkLock(ref); err != nil {
		return err
	}
	if err := gokeyring.Set(Service, string(ref), value); err != nil {
		return fmt.Errorf("keyring: storing %s: %s", ref, redact(err.Error(), value))
	}
	return nil
}

// Delete removes ref; a missing one is not an error.
func (k *Keychain) Delete(_ context.Context, ref ports.SecretRef) error {
	if err := checkLock(ref); err != nil {
		return err
	}
	if err := gokeyring.Delete(Service, string(ref)); err != nil && !errors.Is(err, gokeyring.ErrNotFound) {
		return fmt.Errorf("keyring: deleting %s: %w", ref, err)
	}
	return nil
}
