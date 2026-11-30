package keyring

import (
	"context"
	"errors"
	"strings"
	"testing"

	gokeyring "github.com/zalando/go-keyring"

	"github.com/easycraft/kleia/internal/ports"
)

var _ ports.Secrets = (*Store)(nil)

const secret = "sk-ant-api03-SECRETVALUE0123456789"

func lookupIn(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) { value, ok := vars[name]; return value, ok }
}

func TestKeyringReadWrite(t *testing.T) {
	gokeyring.MockInit()
	store := &Store{lookupEnv: lookupIn(nil)}
	ctx := context.Background()
	if err := store.Set(ctx, "provider/anthropic", secret); err != nil {
		t.Fatal(err)
	}
	if value, err := store.Get(ctx, "provider/anthropic"); err != nil || value != secret {
		t.Fatalf("read = %q, %v", value, err)
	}
	if !store.Has(ctx, "provider/anthropic") {
		t.Error("Has")
	}
	if err := store.Delete(ctx, "provider/anthropic"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, "provider/anthropic"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after deletion: %v", err)
	}
	if err := store.Delete(ctx, "provider/anthropic"); err != nil {
		t.Errorf("deleting a missing secret: %v", err)
	}
}

func TestEnvironmentFallback(t *testing.T) {
	gokeyring.MockInit()
	ctx := context.Background()
	store := &Store{lookupEnv: lookupIn(map[string]string{"KLEIA_SECRET_EMAIL_PERSO": "mdp", "OPENROUTER_API_KEY": "sk-or", "OPENAI_API_KEY": "sk-proj"})}
	if value, _ := store.Get(ctx, "email/perso"); value != "mdp" {
		t.Errorf("KLEIA_SECRET_…: %q", value)
	}
	if value, _ := store.Get(ctx, "provider/openrouter"); value != "sk-or" {
		t.Errorf("usual variable: %q", value)
	}
	if value, _ := store.Get(ctx, "provider/openai"); value != "sk-proj" {
		t.Errorf("OPENAI_API_KEY: %q", value)
	}
	// The keyring takes priority over the environment.
	_ = store.Set(ctx, "provider/openrouter", "depuis-le-coffre")
	if value, _ := store.Get(ctx, "provider/openrouter"); value != "depuis-le-coffre" {
		t.Errorf("priority: %q", value)
	}
}

func TestUnavailableKeyringFallsBackToEnvironment(t *testing.T) {
	gokeyring.MockInitWithError(errors.New("org.freedesktop.secrets introuvable"))
	ctx := context.Background()
	store := &Store{lookupEnv: lookupIn(map[string]string{"ANTHROPIC_API_KEY": secret})}
	if value, err := store.Get(ctx, "provider/anthropic"); err != nil || value != secret {
		t.Fatalf("%q, %v", value, err)
	}
	store.lookupEnv = lookupIn(nil)
	_, err := store.Get(ctx, "provider/anthropic")
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "KLEIA_SECRET_PROVIDER_ANTHROPIC") {
		t.Errorf("error = %v", err)
	}
}

func TestSecretNeverInErrors(t *testing.T) {
	gokeyring.MockInitWithError(errors.New("failure for " + secret))
	store := &Store{lookupEnv: lookupIn(nil)}
	err := store.Set(context.Background(), "provider/anthropic", secret)
	if err == nil || strings.Contains(err.Error(), "SECRETVALUE") {
		t.Errorf("the message reproduces the secret: %v", err)
	}
}

func TestRefsAreValidated(t *testing.T) {
	gokeyring.MockInit()
	store := &Store{lookupEnv: lookupIn(nil)}
	for _, ref := range []ports.SecretRef{"", "Provider/X", "a b", "../x"} {
		if _, err := store.Get(context.Background(), ref); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%q accepted", ref)
		}
	}
	if EnvName("provider/open-router.v2") != "KLEIA_SECRET_PROVIDER_OPEN_ROUTER_V2" {
		t.Errorf("EnvName = %s", EnvName("provider/open-router.v2"))
	}
	if Mask(secret) != "••••6789" || Mask("court") != "••••" {
		t.Errorf("Mask = %s", Mask(secret))
	}
}
