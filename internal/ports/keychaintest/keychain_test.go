package keychaintest_test

import (
	"context"
	"errors"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/keychaintest"
)

func TestFakeKeychain(t *testing.T) {
	ctx := context.Background()
	k := keychaintest.New()
	if _, err := k.Get(ctx, ports.LockPassphraseRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("empty: %v", err)
	}
	if err := k.Put(ctx, ports.LockPassphraseRef, "v"); err != nil {
		t.Fatal(err)
	}
	if v, err := k.Get(ctx, ports.LockPassphraseRef); err != nil || v != "v" {
		t.Fatalf("get = %q, %v", v, err)
	}
	if err := k.Delete(ctx, ports.LockPassphraseRef); err != nil {
		t.Fatal(err)
	}
	if err := k.Delete(ctx, ports.LockPassphraseRef); err != nil {
		t.Fatalf("deleting a missing ref: %v", err)
	}
	down := errors.New("down")
	k.Fail(down)
	if _, err := k.Get(ctx, ports.LockPassphraseRef); !errors.Is(err, down) {
		t.Fatalf("get while failing: %v", err)
	}
	if err := k.Put(ctx, ports.LockPassphraseRef, "v"); !errors.Is(err, down) {
		t.Fatalf("put while failing: %v", err)
	}
	if err := k.Delete(ctx, ports.LockPassphraseRef); !errors.Is(err, down) {
		t.Fatalf("delete while failing: %v", err)
	}
	k.Fail(nil)
	if _, err := k.Get(ctx, ports.LockPassphraseRef); !errors.Is(err, ports.ErrSecretNotFound) {
		t.Fatalf("after Fail(nil): %v", err)
	}
}
