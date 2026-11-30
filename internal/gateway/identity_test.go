package gateway_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/gateway"
)

func TestSingleKeyWithoutKeyAcceptsEveryCaller(t *testing.T) {
	identities := gateway.SingleKey("")
	for _, presented := range []string{"", "anything"} {
		if id, err := identities.Resolve(context.Background(), presented); err != nil || id != gateway.DefaultIdentity {
			t.Errorf("%q: %q, %v", presented, id, err)
		}
	}
}

func TestSingleKeyRequiresTheKey(t *testing.T) {
	key := strings.Repeat("k", 40)
	identities := gateway.SingleKey(key)
	if id, err := identities.Resolve(context.Background(), key); err != nil || id != gateway.DefaultIdentity {
		t.Errorf("the key: %q, %v", id, err)
	}
	for _, presented := range []string{"", "short", key + "x", strings.Repeat("j", 40)} {
		if id, err := identities.Resolve(context.Background(), presented); !errors.Is(err, gateway.ErrUnauthenticated) || id != "" {
			t.Errorf("%q: %q, %v", presented, id, err)
		}
	}
}

func TestIdentityTravelsInTheContext(t *testing.T) {
	if _, ok := gateway.IdentityFrom(context.Background()); ok {
		t.Error("an identity in a bare context")
	}
	ctx := gateway.WithIdentity(context.Background(), "alice")
	if id, ok := gateway.IdentityFrom(ctx); !ok || id != "alice" {
		t.Errorf("identity %q, %v", id, ok)
	}
}
