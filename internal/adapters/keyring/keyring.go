// Package keyring implements the Secrets port with the operating system's
// (Trousseau macOS, Gestionnaire d'identification Windows, Secret Service sous
// Linux), with an environment variable as a fallback.
//
// Values are never written to a file, nor reproduced in an error
// message or a journal: only the references are.
package keyring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/ports"
)

// Service is the name under which secrets are stored in the keyring.
const Service = "Kleia"

// ErrNotFound is returned when a secret is neither in the keyring nor
// the environment. It is the port sentinel ports.ErrSecretNotFound.
var ErrNotFound = ports.ErrSecretNotFound

var nonAlnum = regexp.MustCompile(`[^A-Z0-9]+`)

// Aliases maps references to usual environment variables.
var Aliases = map[ports.SecretRef]string{
	"provider/anthropic":  "ANTHROPIC_API_KEY",
	"provider/openai":     "OPENAI_API_KEY",
	"provider/openrouter": "OPENROUTER_API_KEY",
}

// EnvName returns the fallback environment variable of a reference:
// provider/anthropic → KLEIA_SECRET_PROVIDER_ANTHROPIC.
func EnvName(ref ports.SecretRef) string {
	return "KLEIA_SECRET_" + strings.Trim(nonAlnum.ReplaceAllString(strings.ToUpper(string(ref)), "_"), "_")
}

// Store is the keyring.
type Store struct {
	lookupEnv func(string) (string, bool)
}

// New creates the keyring.
func New() *Store {
	return &Store{lookupEnv: os.LookupEnv}
}

// lockPrefix is the partition of the lock's secrets (ADR 0042): only the
// Keychain reaches it, never the Store and its environment fallback.
const lockPrefix = "lock/"

func check(ref ports.SecretRef) error {
	if !ref.Valid() {
		return fmt.Errorf("keyring: invalid reference %q", ref)
	}
	if strings.HasPrefix(string(ref), lockPrefix) {
		return fmt.Errorf("keyring: %s belongs to the lock keychain", ref)
	}
	return nil
}

// Get implements ports.Secrets: keyring first, then KLEIA_SECRET_…,
// then the provider's usual variable (ANTHROPIC_API_KEY…).
func (s *Store) Get(_ context.Context, ref ports.SecretRef) (string, error) {
	if err := check(ref); err != nil {
		return "", err
	}
	value, err := gokeyring.Get(Service, string(ref))
	if err == nil && value != "" {
		return value, nil
	}
	for _, name := range []string{EnvName(ref), Aliases[ref]} {
		if name == "" {
			continue
		}
		if v, ok := s.lookupEnv(name); ok && v != "" {
			return v, nil
		}
	}
	if err != nil && !errors.Is(err, gokeyring.ErrNotFound) {
		// Keyring unavailable (Linux without Secret Service…): the message
		// contains only the reference.
		return "", fmt.Errorf("keyring: %s: keychain unavailable and variable %s absente: %w", ref, EnvName(ref), ErrNotFound)
	}
	return "", fmt.Errorf("keyring: %s: %w", ref, ErrNotFound)
}

// Set stores a secret in the keyring.
func (s *Store) Set(_ context.Context, ref ports.SecretRef, value string) error {
	if err := check(ref); err != nil {
		return err
	}
	if value == "" {
		return errors.New("keyring: valeur vide")
	}
	if err := gokeyring.Set(Service, string(ref), value); err != nil {
		return fmt.Errorf("keyring: storing %s: %s", ref, redact(err.Error(), value))
	}
	return nil
}

// Delete removes a secret from the keyring. A missing secret is not an
// error.
func (s *Store) Delete(_ context.Context, ref ports.SecretRef) error {
	if err := check(ref); err != nil {
		return err
	}
	if err := gokeyring.Delete(Service, string(ref)); err != nil && !errors.Is(err, gokeyring.ErrNotFound) {
		return fmt.Errorf("keyring: suppression de %s: %w", ref, err)
	}
	return nil
}

// Has tells whether a secret is available, without returning it (masked display
// in the settings).
func (s *Store) Has(ctx context.Context, ref ports.SecretRef) bool {
	_, err := s.Get(ctx, ref)
	return err == nil
}

// Mask returns a displayable version of a secret: its last 4 characters.
func Mask(value string) string {
	if len(value) <= 8 {
		return "••••"
	}
	return "••••" + value[len(value)-4:]
}

func redact(msg, value string) string {
	if value == "" {
		return msg
	}
	return strings.ReplaceAll(msg, value, Mask(value))
}
