package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/applog"
	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

// Steps of the Logs switch (E15-4): errors are sent through the Wails
// boundary (wails.Classify) while slog's default logger is the application
// handler wrapping a recorder, driven by the real incognito state of the
// incognito world (incognito_steps_test.go).

// logRecorder is a goroutine-safe sink for the text of the log records.
type logRecorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (r *logRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}

func (r *logRecorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

var (
	logs        *logRecorder
	logsPrev    *slog.Logger
	logsOutcome *errcode.Error
)

func initIncognitoLogs(sc *godog.ScenarioContext) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if logsPrev != nil {
			slog.SetDefault(logsPrev)
		}
		logs, logsPrev, logsOutcome = nil, nil, nil
		return ctx, nil
	})

	step(sc, `^the application log is recorded$`, func() error {
		if inc == nil || inc.mode == nil {
			return errors.New("the app has not started")
		}
		logs = &logRecorder{}
		logsPrev = slog.Default()
		next := slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})
		slog.SetDefault(slog.New(applog.NewHandler(next, inc.mode)))
		return nil
	})

	reach := func(text string) {
		logsOutcome = wails.Classify(errors.New(text))
	}
	step(sc, `^an unexpected error "([^"]+)" reaches the Wails boundary$`, reach)
	step(sc, `^an unexpected error "([^"]+)" reached the Wails boundary$`, reach)

	step(sc, `^the application log holds the error "([^"]+)"$`, func(text string) error {
		if got := logs.text(); !strings.Contains(got, text) {
			return fmt.Errorf("the application log does not hold %q: %q", text, got)
		}
		return nil
	})
	step(sc, `^the application log does not hold the error "([^"]+)"$`, func(text string) error {
		if got := logs.text(); strings.Contains(got, text) {
			return fmt.Errorf("the application log holds %q: %q", text, got)
		}
		return nil
	})
	step(sc, `^the application log is empty$`, func() error {
		if got := logs.text(); got != "" {
			return fmt.Errorf("the application log is not empty: %q", got)
		}
		return nil
	})
	step(sc, `^the frontend still receives the code "([^"]+)" for it$`, func(code string) error {
		if logsOutcome == nil || string(logsOutcome.Code) != code {
			return fmt.Errorf("the frontend receives %w, expected the code %q", logsOutcome, code)
		}
		return nil
	})
}
