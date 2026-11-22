package ports

import (
	"context"
	"errors"
	"regexp"
)

// ErrSecretNotFound is wrapped by a Secrets adapter whose store holds no
// secret under the reference, so that a caller tells a missing secret from
// a store that fails.
var ErrSecretNotFound = errors.New("secret not found")

// Secrets is the vault port. Secrets are read by reference:
// the configuration never holds a key in clear.
//
// Get returns an error wrapping ErrSecretNotFound when the ref is neither in
// the keychain nor in the environment; adapters test this sentinel, never an
// adapter's own error.
type Secrets interface {
	Get(ctx context.Context, ref SecretRef) (string, error)
}

// SecretRef references a vault secret (e.g. "provider/anthropic").
type SecretRef string

// secretRefPattern: lowercase segments separated by "/" (provider/anthropic).
var secretRefPattern = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*(/[a-z0-9_-]+(\.[a-z0-9_-]+)*)*$`)

// Valid tells whether the reference is well formed. A value that is not
// one (a key pasted by mistake, a path) is refused.
func (r SecretRef) Valid() bool {
	return secretRefPattern.MatchString(string(r))
}
