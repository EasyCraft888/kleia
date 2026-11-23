package ports

import "context"

// The keychain refs of the local lock (ADR 0042). They are read from the
// keychain only, never from the environment.
const (
	// LockPassphraseRef holds the Argon2id verifier of the passphrase.
	LockPassphraseRef SecretRef = "lock/passphrase"
	// LockFactorRef holds the record of the second factor.
	LockFactorRef SecretRef = "lock/factor"
	// LockAttemptsRef holds the persisted backoff of wrong attempts.
	LockAttemptsRef SecretRef = "lock/attempts"
)

// Keychain is the small store of the lock's secrets in the system keychain:
// get, put and delete by ref. Unlike Secrets, it has no environment fallback.
//
// Get returns an error wrapping ErrSecretNotFound when nothing is stored
// under the ref; any other error means the keychain did not answer. Delete
// of a missing ref is not an error.
type Keychain interface {
	Get(ctx context.Context, ref SecretRef) (string, error)
	Put(ctx context.Context, ref SecretRef, value string) error
	Delete(ctx context.Context, ref SecretRef) error
}
