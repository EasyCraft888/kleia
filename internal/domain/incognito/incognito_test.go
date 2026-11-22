package incognito_test

import (
	"context"
	"os"
	"testing"

	"github.com/easycraft/kleia/internal/domain/incognito"
	"github.com/easycraft/kleia/internal/ports"
)

func TestStartsOffAndFreezesSwitches(t *testing.T) {
	cur := ports.IncognitoSettings{AuditLog: true, History: true, Logs: true}
	m := incognito.New(func() ports.Settings { return ports.Settings{Incognito: cur} })
	if m.State().Active {
		t.Fatal("must start off")
	}
	ctx := context.Background()
	_ = m.Activate(ctx)
	cur.Logs = false
	if st := m.State(); !st.Active || !st.Switches.Logs {
		t.Fatalf("switches not frozen: %+v", st)
	}
	_ = m.Deactivate(ctx)
	if st := m.State(); st.Active || st.Switches != (ports.IncognitoSettings{}) {
		t.Fatalf("after deactivate: %+v", st)
	}
	_ = m.Activate(ctx)
	if st := m.State(); st.Switches.Logs {
		t.Fatalf("re-activation must re-read: %+v", st)
	}
}

func TestSubscribersAreNotified(t *testing.T) {
	m := incognito.New(func() ports.Settings { return ports.Settings{} })
	ch, cancel := m.Subscribe()
	ctx := context.Background()
	_ = m.Activate(ctx)
	if st := <-ch; !st.Active {
		t.Fatalf("activation: %+v", st)
	}
	_ = m.Activate(ctx) // no change, no event
	_ = m.Deactivate(ctx)
	if st := <-ch; st.Active {
		t.Fatalf("deactivation: %+v", st)
	}
	select {
	case st := <-ch:
		t.Fatalf("unexpected event %+v", st)
	default:
	}
	cancel()
	cancel() // idempotent
	if _, ok := <-ch; ok {
		t.Fatal("channel must be closed")
	}
	_ = m.Activate(ctx) // no subscriber left, must not panic
}

func TestSlowSubscriberKeepsLatest(t *testing.T) {
	m := incognito.New(func() ports.Settings { return ports.Settings{} })
	ch, cancel := m.Subscribe()
	defer cancel()
	ctx := context.Background()
	_ = m.Activate(ctx)
	_ = m.Deactivate(ctx)
	if st := <-ch; st.Active {
		t.Fatalf("latest state expected, got %+v", st)
	}
}

func TestWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	m := incognito.New(func() ports.Settings { return ports.Settings{} })
	_ = m.Activate(context.Background())
	_ = m.Deactivate(context.Background())
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("files written: %v", entries)
	}
}
