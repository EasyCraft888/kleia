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
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (buffer *syncBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.Write(data) //nolint:wrapcheck // a test double
}

func (buffer *syncBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.String()
}

// The default slog handler writes through the log package, which
// slog.SetDefault redirects to the new default: wrapping it deadlocked on the
// first record.
func TestInstallLogsWithoutDeadlock(t *testing.T) {
	previousLogger, previousOutput, previousFlags := slog.Default(), log.Writer(), log.Flags()
	deadlocked := false
	t.Cleanup(func() {
		slog.SetDefault(previousLogger)
		if !deadlocked { // the stuck goroutine holds the log mutex for good
			log.SetOutput(previousOutput)
			log.SetFlags(previousFlags)
		}
	})

	var out syncBuffer
	mode := &mode{}
	applog.Install(&out, mode)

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

	mode.set(true, true)
	slog.Info("silenced")
	log.Printf("silenced too")
	if strings.Contains(out.String(), "silenced") {
		t.Errorf("incognito logs switch did not silence: %q", out.String())
	}
}
