// Package keychaintest provides an in-memory fake ports.Keychain for tests,
// with a switch that makes every call fail as an unavailable keychain does.
package keychaintest

import (
	"context"
	"fmt"
	"sync"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Keychain = (*Keychain)(nil)

// Keychain is the fake, safe for concurrent use.
type Keychain struct {
	mu     sync.Mutex
	values map[ports.SecretRef]string
	err    error
}

// New returns an empty fake keychain.
func New() *Keychain {
	return &Keychain{values: map[ports.SecretRef]string{}}
}

// Fail makes every later call fail with err; nil makes it answer again.
func (k *Keychain) Fail(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.err = err
}

// Get returns the value under ref, or an error wrapping
// ports.ErrSecretNotFound.
func (k *Keychain) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.err != nil {
		return "", k.err
	}
	v, ok := k.values[ref]
	if !ok {
		return "", fmt.Errorf("keychaintest: %s: %w", ref, ports.ErrSecretNotFound)
	}
	return v, nil
}

// Put stores value under ref.
func (k *Keychain) Put(_ context.Context, ref ports.SecretRef, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.err != nil {
		return k.err
	}
	k.values[ref] = value
	return nil
}

// Delete removes ref; a missing ref is not an error.
func (k *Keychain) Delete(_ context.Context, ref ports.SecretRef) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.err != nil {
		return k.err
	}
	delete(k.values, ref)
	return nil
}
