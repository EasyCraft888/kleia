package applog_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/applog"
	"github.com/easycraft/kleia/internal/ports"
)

type mode struct {
	mu sync.Mutex
	st ports.IncognitoState
}

func (m *mode) State() ports.IncognitoState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}
func (m *mode) set(active, logs bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = ports.IncognitoState{Active: active, Switches: ports.IncognitoSettings{Logs: logs}}
}
func (m *mode) Activate(context.Context) error   { return nil }
func (m *mode) Deactivate(context.Context) error { return nil }
func (m *mode) Subscribe() (<-chan ports.IncognitoState, func()) {
	return nil, func() {}
}

var levels = []struct {
	name  string
	level slog.Level
}{
	{"debug", slog.LevelDebug},
	{"info", slog.LevelInfo},
	{"warn", slog.LevelWarn},
	{"error", slog.LevelError},
}

func newPair(m ports.Incognito) (*slog.Logger, *slog.Logger, *bytes.Buffer, *bytes.Buffer) {
	var got, want bytes.Buffer
	opts := &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{} // a fixed output to compare byte for byte
		}
		return a
	}}
	wrapped := slog.New(applog.NewHandler(slog.NewTextHandler(&got, opts), m))
	plain := slog.New(slog.NewTextHandler(&want, opts))
	return wrapped, plain, &got, &want
}

func TestOutputByState(t *testing.T) {
	cases := []struct {
		name         string
		active, logs bool
		silenced     bool
	}{
		{"off, logs in effect setting", false, true, false},
		{"off, logs not set", false, false, false},
		{"on, logs in effect", true, true, true},
		{"on, logs not in effect", true, false, false},
	}
	for _, c := range cases {
		for _, l := range levels {
			t.Run(c.name+"/"+l.name, func(t *testing.T) {
				m := &mode{}
				m.set(c.active, c.logs)
				wrapped, plain, got, want := newPair(m)
				ctx := context.Background()
				wrapped.Log(ctx, l.level, "msg", "k", "v")
				plain.Log(ctx, l.level, "msg", "k", "v")
				if c.silenced {
					if got.Len() != 0 {
						t.Fatalf("output while silenced: %q", got)
					}
					if wrapped.Enabled(ctx, l.level) {
						t.Error("Enabled while silenced")
					}
					return
				}
				if got.String() != want.String() || got.Len() == 0 {
					t.Fatalf("got %q, want %q", got, want)
				}
				if !wrapped.Enabled(ctx, l.level) {
					t.Error("not Enabled while logging")
				}
			})
		}
	}
}

func TestStateFlips(t *testing.T) {
	m := &mode{}
	wrapped, _, got, _ := newPair(m)
	derived := wrapped.With("a", 1).WithGroup("g")
	steps := []struct {
		active, logs bool
		logged       bool
	}{
		{false, true, true},
		{true, true, false},
		{true, false, true},
		{false, true, true},
		{true, true, false},
	}
	for i, s := range steps {
		m.set(s.active, s.logs)
		got.Reset()
		wrapped.Info("direct")
		derived.Error("derived", "x", 2)
		if (got.Len() != 0) != s.logged {
			t.Fatalf("step %d: logged=%v, output %q", i, got.Len() != 0, got)
		}
	}
}

func TestDerivedHandlersKeepAttrsAndGroups(t *testing.T) {
	m := &mode{}
	wrapped, plain, got, want := newPair(m)
	wrapped.With("a", 1).WithGroup("g").Info("m", "x", 2)
	plain.With("a", 1).WithGroup("g").Info("m", "x", 2)
	if got.String() != want.String() {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNilModeNeverSilences(t *testing.T) {
	var got bytes.Buffer
	l := slog.New(applog.NewHandler(slog.NewTextHandler(&got, nil), nil))
	l.Info("hello")
	if got.Len() == 0 {
		t.Fatal("nothing logged")
	}
}

func TestEnabledHonoursNextLevel(t *testing.T) {
	m := &mode{}
	var got bytes.Buffer
	l := slog.New(applog.NewHandler(slog.NewTextHandler(&got, &slog.HandlerOptions{Level: slog.LevelWarn}), m))
	if l.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("info enabled below the next handler's level")
	}
	if !l.Enabled(context.Background(), slog.LevelError) {
		t.Error("error not enabled")
	}
}
