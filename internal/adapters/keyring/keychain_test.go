package keyring

import (
	"context"
	"errors"
	"testing"

	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/ports"
)

func TestKeychainReadWriteDelete(t *testing.T) {
	gokeyring.MockInit()
	ctx := context.Background()
	k := NewKeychain()
	if _, err := k.Get(ctx, ports.LockPassphraseRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("empty: %v", err)
	}
	if err := k.Put(ctx, ports.LockPassphraseRef, "$argon2id$x"); err != nil {
		t.Fatal(err)
	}
	if v, err := k.Get(ctx, ports.LockPassphraseRef); err != nil || v != "$argon2id$x" {
		t.Fatalf("get = %q, %v", v, err)
	}
	if err := k.Delete(ctx, ports.LockPassphraseRef); err != nil {
		t.Fatal(err)
	}
	if err := k.Delete(ctx, ports.LockPassphraseRef); err != nil {
		t.Fatalf("deleting a missing ref: %v", err)
	}
}

func TestKeychainIgnoresTheEnvironment(t *testing.T) {
	gokeyring.MockInit()
	t.Setenv(EnvName(ports.LockPassphraseRef), "$argon2id$injected")
	if _, err := NewKeychain().Get(context.Background(), ports.LockPassphraseRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("the environment answered: %v", err)
	}
}

func TestKeychainUnavailable(t *testing.T) {
	gokeyring.MockInitWithError(errors.New("org.freedesktop.secrets not found"))
	defer gokeyring.MockInit()
	ctx := context.Background()
	k := NewKeychain()
	if _, err := k.Get(ctx, ports.LockAttemptsRef); err == nil || errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("get: %v, want an unavailable keychain", err)
	}
	if err := k.Put(ctx, ports.LockAttemptsRef, "1:2"); err == nil {
		t.Fatal("put accepted")
	}
	if err := k.Delete(ctx, ports.LockAttemptsRef); err == nil {
		t.Fatal("delete accepted")
	}
}

func TestKeychainAndStoreArePartitioned(t *testing.T) {
	gokeyring.MockInit()
	ctx := context.Background()
	k := NewKeychain()
	if _, err := k.Get(ctx, "provider/anthropic"); err == nil {
		t.Error("the keychain read a provider key")
	}
	if err := k.Put(ctx, "email/perso", "x"); err == nil {
		t.Error("the keychain wrote outside lock/")
	}
	if err := k.Delete(ctx, "Not A Ref"); err == nil {
		t.Error("the keychain accepted an invalid ref")
	}
	s := &Store{lookupEnv: env(map[string]string{EnvName(ports.LockPassphraseRef): "x"})}
	if _, err := s.Get(ctx, ports.LockPassphraseRef); err == nil {
		t.Error("the store read lock/passphrase")
	}
	if err := s.Set(ctx, ports.LockPassphraseRef, "x"); err == nil {
		t.Error("the store wrote lock/passphrase")
	}
	if err := s.Delete(ctx, ports.LockFactorRef); err == nil {
		t.Error("the store deleted lock/factor")
	}
}
