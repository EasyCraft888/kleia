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

// Secrets est le port du coffre-fort. Les secrets se lisent par référence :
// la configuration ne contient jamais de clé en clair.
//
// Get returns an error wrapping ErrSecretNotFound when the ref is neither in
// the keychain nor in the environment; adapters test this sentinel, never an
// adapter's own error.
type Secrets interface {
	Get(ctx context.Context, ref SecretRef) (string, error)
}

// SecretRef référence un secret du coffre-fort (ex. « provider/anthropic »).
type SecretRef string

// secretRefPattern : segments en minuscules séparés par « / » (provider/anthropic).
var secretRefPattern = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*(/[a-z0-9_-]+(\.[a-z0-9_-]+)*)*$`)

// Valid indique si la référence est bien formée. Une valeur qui n'en est pas
// une (une clé collée par erreur, un chemin) est refusée.
func (r SecretRef) Valid() bool {
	return secretRefPattern.MatchString(string(r))
}
