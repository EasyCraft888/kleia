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
	mu    sync.Mutex
	state ports.IncognitoState
}

func (mode *mode) State() ports.IncognitoState {
	mode.mu.Lock()
	defer mode.mu.Unlock()
	return mode.state
}
func (mode *mode) set(active, logs bool) {
	mode.mu.Lock()
	defer mode.mu.Unlock()
	mode.state = ports.IncognitoState{Active: active, Switches: ports.IncognitoSettings{Logs: logs}}
}
func (mode *mode) Activate(context.Context) error   { return nil }
func (mode *mode) Deactivate(context.Context) error { return nil }
func (mode *mode) Subscribe() (<-chan ports.IncognitoState, func()) {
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

func newPair(incognito ports.Incognito) (*slog.Logger, *slog.Logger, *bytes.Buffer, *bytes.Buffer) {
	var got, want bytes.Buffer
	options := &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: func(_ []string, attribute slog.Attr) slog.Attr {
		if attribute.Key == slog.TimeKey {
			return slog.Attr{} // a fixed output to compare byte for byte
		}
		return attribute
	}}
	wrapped := slog.New(applog.NewHandler(slog.NewTextHandler(&got, options), incognito))
	plain := slog.New(slog.NewTextHandler(&want, options))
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
	for _, testCase := range cases {
		for _, level := range levels {
			t.Run(testCase.name+"/"+level.name, func(t *testing.T) {
				mode := &mode{}
				mode.set(testCase.active, testCase.logs)
				wrapped, plain, got, want := newPair(mode)
				ctx := context.Background()
				wrapped.Log(ctx, level.level, "msg", "k", "v")
				plain.Log(ctx, level.level, "msg", "k", "v")
				if testCase.silenced {
					if got.Len() != 0 {
						t.Fatalf("output while silenced: %q", got)
					}
					if wrapped.Enabled(ctx, level.level) {
						t.Error("Enabled while silenced")
					}
					return
				}
				if got.String() != want.String() || got.Len() == 0 {
					t.Fatalf("got %q, want %q", got, want)
				}
				if !wrapped.Enabled(ctx, level.level) {
					t.Error("not Enabled while logging")
				}
			})
		}
	}
}

func TestStateFlips(t *testing.T) {
	mode := &mode{}
	wrapped, _, got, _ := newPair(mode)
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
	for i, step := range steps {
		mode.set(step.active, step.logs)
		got.Reset()
		wrapped.Info("direct")
		derived.Error("derived", "x", 2)
		if (got.Len() != 0) != step.logged {
			t.Fatalf("step %d: logged=%v, output %q", i, got.Len() != 0, got)
		}
	}
}

func TestDerivedHandlersKeepAttrsAndGroups(t *testing.T) {
	mode := &mode{}
	wrapped, plain, got, want := newPair(mode)
	wrapped.With("a", 1).WithGroup("g").Info("m", "x", 2)
	plain.With("a", 1).WithGroup("g").Info("m", "x", 2)
	if got.String() != want.String() {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNilModeNeverSilences(t *testing.T) {
	var got bytes.Buffer
	logger := slog.New(applog.NewHandler(slog.NewTextHandler(&got, nil), nil))
	logger.Info("hello")
	if got.Len() == 0 {
		t.Fatal("nothing logged")
	}
}

func TestEnabledHonoursNextLevel(t *testing.T) {
	mode := &mode{}
	var got bytes.Buffer
	logger := slog.New(applog.NewHandler(slog.NewTextHandler(&got, &slog.HandlerOptions{Level: slog.LevelWarn}), mode))
	if logger.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("info enabled below the next handler's level")
	}
	if !logger.Enabled(context.Background(), slog.LevelError) {
		t.Error("error not enabled")
	}
}
