package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"golang.org/x/oauth2"

	"github.com/easycraft/kleia/internal/ports"
)

// Cache keeps the access tokens of every account in memory, for the life of
// the application: cmd/assistant creates one. An entry is keyed by the
// digest of the refresh token's reference and value, so a new sign-in,
// another account of the same id, or a replaced refresh token never reuses
// an access token.
type Cache struct {
	mu      sync.Mutex
	entries map[string]*entry
}

// entry is one refresh token's access token; its mutex serializes the
// refreshes of the account.
type entry struct {
	mu     sync.Mutex
	token  *oauth2.Token
	scopes []string
}

// NewCache creates an empty cache.
func NewCache() *Cache {
	return &Cache{entries: map[string]*entry{}}
}

func cacheKey(ref ports.SecretRef, refresh string) string {
	sum := sha256.Sum256([]byte(string(ref) + "\x00" + refresh))
	return hex.EncodeToString(sum[:])
}

func (c *Cache) entry(key string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		e = &entry{}
		c.entries[key] = e
	}
	return e
}

// Token is a valid access token and the scopes the account was granted.
type Token struct {
	Access string
	Scopes []string
}

// Granted tells whether the token was granted scope, as asked or, for
// Microsoft Graph, fully qualified under GraphResource; scopes compare
// case-insensitively, as both providers treat them.
func (t Token) Granted(scope string) bool {
	return slices.ContainsFunc(t.Scopes, func(s string) bool {
		return strings.EqualFold(s, scope) || strings.EqualFold(strings.TrimPrefix(strings.ToLower(s), GraphResource), scope)
	})
}

// Account is an account as its token source sees it: its own client, a
// public one (empty: the provider's default), and the keychain reference of
// its refresh token.
type Account struct {
	ClientID     string
	RefreshToken ports.SecretRef
}

// Source is the access tokens of one account, from the cache.
type Source struct {
	cache *Cache
	p     Provider
	acc   Account
	store Store
}

// Source returns the token source of an account, its refresh token read
// from store. It does not reach the provider.
func (c *Cache) Source(p Provider, acc Account, store Store) (*Source, error) {
	if !acc.RefreshToken.Valid() || (acc.ClientID == "" && p.Default.ID == "") {
		return nil, fmt.Errorf("%w: not an OAuth account", ErrInvalidAccount)
	}
	if store == nil {
		return nil, fmt.Errorf("%w: no secret store", ErrInvalidAccount)
	}
	return &Source{cache: c, p: p, acc: acc, store: store}, nil
}

// Token returns a valid access token: the cached one, else a new one from
// the refresh token read from the store, on every call. A refresh token the
// provider replaced is written back under the same reference; a failure to
// write it is logged with the reference only. A refused refresh token is
// ErrAuthFailed, a provider that fails ErrUnreachable; the tokens are kept
// either way.
func (s *Source) Token(ctx context.Context) (Token, error) {
	refresh, err := s.store.Get(ctx, s.acc.RefreshToken)
	if (err == nil && refresh == "") || errors.Is(err, ports.ErrSecretNotFound) {
		return Token{}, fmt.Errorf("%w: %w", ErrAuthFailed, errNoRefreshToken)
	}
	if err != nil {
		// A keychain that fails did not refuse the credentials.
		return Token{}, fmt.Errorf("oauth: read the refresh token: %w", err)
	}
	e := s.cache.entry(cacheKey(s.acc.RefreshToken, refresh))
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.token.Valid() {
		return Token{Access: e.token.AccessToken, Scopes: e.scopes}, nil
	}
	// The account's own client is a public one (outlook); without one,
	// the provider's default, Kleia's (gmail, ADR 0042).
	clientID, secret := s.acc.ClientID, ""
	if clientID == "" {
		clientID, secret = s.p.Default.ID, s.p.Default.Secret
	}
	tok, err := s.p.config(clientID, secret, "").TokenSource(tokenContext(ctx), &oauth2.Token{RefreshToken: refresh}).Token()
	if err != nil {
		return Token{}, tokenError(ctx, err)
	}
	granted := scopes(tok)
	if len(granted) == 0 {
		granted = e.scopes
	}
	e.token, e.scopes = tok, granted
	if tok.RefreshToken != "" && tok.RefreshToken != refresh {
		switch err := s.store.Set(ctx, s.acc.RefreshToken, tok.RefreshToken); {
		case errors.Is(err, errReadOnly):
			// A connection test: the stored refresh token stays, and stays
			// valid; the replaced one is forgotten, with no entry of its own.
		case err != nil:
			slog.Warn("oauth: the replaced refresh token was not saved", "ref", string(s.acc.RefreshToken))
		default:
			next := s.cache.entry(cacheKey(s.acc.RefreshToken, tok.RefreshToken))
			if next != e {
				next.mu.Lock()
				next.token, next.scopes = tok, granted
				next.mu.Unlock()
			}
		}
	}
	return Token{Access: tok.AccessToken, Scopes: granted}, nil
}

// ReadOnly is the keychain as the connection test of the settings sees it
// (ports.Secrets): a refresh token replaced during the test is not written
// back. The access token stays cached under the stored refresh token, never
// under the replaced one, which nothing holds.
func ReadOnly(secrets ports.Secrets) Store { return readOnly{secrets} }

type readOnly struct{ ports.Secrets }

// errReadOnly: the store of a connection test writes nothing.
var errReadOnly = errors.New("oauth: a connection test writes nothing")

func (readOnly) Set(context.Context, ports.SecretRef, string) error { return errReadOnly }
