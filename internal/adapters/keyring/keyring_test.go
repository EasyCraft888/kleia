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

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
}

func TestKeyringReadWrite(t *testing.T) {
	gokeyring.MockInit()
	s := &Store{lookupEnv: env(nil)}
	ctx := context.Background()
	if err := s.Set(ctx, "provider/anthropic", secret); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get(ctx, "provider/anthropic"); err != nil || v != secret {
		t.Fatalf("lecture = %q, %v", v, err)
	}
	if !s.Has(ctx, "provider/anthropic") {
		t.Error("Has")
	}
	if err := s.Delete(ctx, "provider/anthropic"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "provider/anthropic"); !errors.Is(err, ErrNotFound) {
		t.Errorf("après suppression : %v", err)
	}
	if err := s.Delete(ctx, "provider/anthropic"); err != nil {
		t.Errorf("suppression d'un secret absent : %v", err)
	}
}

func TestEnvironmentFallback(t *testing.T) {
	gokeyring.MockInit()
	ctx := context.Background()
	s := &Store{lookupEnv: env(map[string]string{"KLEIA_SECRET_EMAIL_PERSO": "mdp", "OPENROUTER_API_KEY": "sk-or", "OPENAI_API_KEY": "sk-proj"})}
	if v, _ := s.Get(ctx, "email/perso"); v != "mdp" {
		t.Errorf("KLEIA_SECRET_… : %q", v)
	}
	if v, _ := s.Get(ctx, "provider/openrouter"); v != "sk-or" {
		t.Errorf("variable usuelle : %q", v)
	}
	if v, _ := s.Get(ctx, "provider/openai"); v != "sk-proj" {
		t.Errorf("OPENAI_API_KEY : %q", v)
	}
	// Le coffre-fort a priorité sur l'environnement.
	_ = s.Set(ctx, "provider/openrouter", "depuis-le-coffre")
	if v, _ := s.Get(ctx, "provider/openrouter"); v != "depuis-le-coffre" {
		t.Errorf("priorité : %q", v)
	}
}

func TestUnavailableKeyringFallsBackToEnvironment(t *testing.T) {
	gokeyring.MockInitWithError(errors.New("org.freedesktop.secrets introuvable"))
	ctx := context.Background()
	s := &Store{lookupEnv: env(map[string]string{"ANTHROPIC_API_KEY": secret})}
	if v, err := s.Get(ctx, "provider/anthropic"); err != nil || v != secret {
		t.Fatalf("%q, %v", v, err)
	}
	s.lookupEnv = env(nil)
	_, err := s.Get(ctx, "provider/anthropic")
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "KLEIA_SECRET_PROVIDER_ANTHROPIC") {
		t.Errorf("erreur = %v", err)
	}
}

func TestSecretNeverInErrors(t *testing.T) {
	gokeyring.MockInitWithError(errors.New("échec pour " + secret))
	s := &Store{lookupEnv: env(nil)}
	err := s.Set(context.Background(), "provider/anthropic", secret)
	if err == nil || strings.Contains(err.Error(), "SECRETVALUE") {
		t.Errorf("le message reproduit le secret : %v", err)
	}
}

func TestRefsAreValidated(t *testing.T) {
	gokeyring.MockInit()
	s := &Store{lookupEnv: env(nil)}
	for _, ref := range []ports.SecretRef{"", "Provider/X", "a b", "../x"} {
		if _, err := s.Get(context.Background(), ref); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%q acceptée", ref)
		}
	}
	if EnvName("provider/open-router.v2") != "KLEIA_SECRET_PROVIDER_OPEN_ROUTER_V2" {
		t.Errorf("EnvName = %s", EnvName("provider/open-router.v2"))
	}
	if Mask(secret) != "••••6789" || Mask("court") != "••••" {
		t.Errorf("Mask = %s", Mask(secret))
	}
}
