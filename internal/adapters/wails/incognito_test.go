package wails_test

import (
	"context"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/incognitotest"
)

func TestIncognitoService(t *testing.T) {
	mode := incognitotest.New()
	events := make(chan ports.IncognitoState, 4)
	service := wails.NewIncognitoService(mode, func(name string, data any) {
		if name != wails.IncognitoChangedEvent {
			t.Errorf("event %q", name)
		}
		events <- data.(ports.IncognitoState)
	})
	ctx := context.Background()
	if service.State().Active {
		t.Fatal("starts off")
	}
	if err := service.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case state := <-events:
		if !state.Active || !service.State().Active {
			t.Fatalf("state %+v", state)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event on activation")
	}
	if err := service.Deactivate(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case state := <-events:
		if state.Active {
			t.Fatalf("state %+v", state)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no event on deactivation")
	}
}
