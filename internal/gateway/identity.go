package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
)

// Identity is who a call is made for. The gateway serves one user today:
// every accepted caller is DefaultIdentity. It is never derived from the
// key's value (ADR 0084), so a later key store can name identities without
// changing the contract.
type Identity string

// DefaultIdentity is the identity of the single user.
const DefaultIdentity Identity = "default"

// ErrUnauthenticated means the caller presented no key, or the wrong one, to a
// gateway that requires one.
var ErrUnauthenticated = errors.New("gateway: unauthenticated")

// Identities resolves the key a caller presented into its identity.
type Identities interface {
	// Resolve returns the identity of presentedKey ("" when the caller sent
	// none), or ErrUnauthenticated.
	Resolve(ctx context.Context, presentedKey string) (Identity, error)
}

type identityKey struct{}

// WithIdentity returns ctx carrying id.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

// IdentityFrom returns the identity ctx carries, if any.
func IdentityFrom(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// SingleKey is the gateway's one key (KLEIA_TOOLKIT_API_KEY). With an empty
// key every caller is DefaultIdentity; otherwise the presented key must
// match, compared in constant time, and a match is DefaultIdentity.
func SingleKey(key string) Identities {
	if key == "" {
		return singleKey{}
	}
	sum := sha256.Sum256([]byte(key))
	return singleKey{sum: &sum}
}

type singleKey struct {
	// sum is the SHA-256 of the key; nil when no key is required. Both
	// sides are hashed so the compare takes the same time whatever the
	// presented key's length.
	sum *[sha256.Size]byte
}

func (single singleKey) Resolve(_ context.Context, presented string) (Identity, error) {
	if single.sum == nil {
		return DefaultIdentity, nil
	}
	got := sha256.Sum256([]byte(presented))
	if presented == "" || subtle.ConstantTimeCompare(got[:], single.sum[:]) != 1 {
		return "", ErrUnauthenticated
	}
	return DefaultIdentity, nil
}
