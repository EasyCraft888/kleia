package applog_test

import (
	"bytes"
	"log"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/adapters/applog"
)

// syncBuffer is written by the logging goroutine and read by the test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p) //nolint:wrapcheck // a test double
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The default slog handler writes through the log package, which
// slog.SetDefault redirects to the new default: wrapping it deadlocked on the
// first record.
func TestInstallLogsWithoutDeadlock(t *testing.T) {
	prevLogger, prevOut, prevFlags := slog.Default(), log.Writer(), log.Flags()
	deadlocked := false
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
		if !deadlocked { // the stuck goroutine holds the log mutex for good
			log.SetOutput(prevOut)
			log.SetFlags(prevFlags)
		}
	})

	var out syncBuffer
	m := &mode{}
	applog.Install(&out, m)

	done := make(chan struct{})
	go func() {
		defer close(done)
		slog.Info("from slog", "k", "v")
		log.Printf("from log")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		deadlocked = true
		t.Fatal("logging after Install did not return: deadlock")
	}

	got := out.String()
	for _, want := range []string{"from slog", "k=v", "from log"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}

	m.set(true, true)
	slog.Info("silenced")
	log.Printf("silenced too")
	if strings.Contains(out.String(), "silenced") {
		t.Errorf("incognito logs switch did not silence: %q", out.String())
	}
}
