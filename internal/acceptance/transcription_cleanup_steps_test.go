package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/cucumber/godog"
)

// Steps of the local transcription added by the dictation (E17-14), on the
// world of the transcription steps: what whisper writes for what is not
// speech, and the files the transcription leaves in the system's temporary
// folder, where it writes the audio it is given.

// tempVariables are the variables the system's temporary folder is read
// from (os.TempDir): TMPDIR on Unix, TMP and TEMP on Windows.
var tempVariables = []string{"TMPDIR", "TMP", "TEMP"}

func initTranscriptionCleanup(sc *godog.ScenarioContext) {
	// The variables as they were before the scenario watched the folder.
	var saved map[string]*string
	restore := func() {
		for name, value := range saved {
			if value == nil {
				_ = os.Unsetenv(name)
			} else {
				_ = os.Setenv(name, *value)
			}
		}
		saved = nil
	}
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		restore()
		return ctx, nil
	})
	world := func() (*transcriptionWorld, error) {
		if trw == nil {
			return nil, errors.New("no transcription runtime: the Background declares it")
		}
		return trw, nil
	}

	step(sc, `^whisper also writes "\[BLANK_AUDIO\]" for the silence after the speech$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.env = append(w.env, "FAKE_WHISPER_NONSPEECH=1")
		w.transcriber = w.build()
		return nil
	})
	step(sc, `^the system's temporary folder is watched$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		dir := filepath.Join(w.dir, "system-temp")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("temporary folder: %w", err)
		}
		saved = map[string]*string{}
		for _, name := range tempVariables {
			if value, ok := os.LookupEnv(name); ok {
				saved[name] = &value
			} else {
				saved[name] = nil
			}
			if err := os.Setenv(name, dir); err != nil {
				return err
			}
		}
		if os.TempDir() != dir {
			return fmt.Errorf("the system's temporary folder is %s, not %s", os.TempDir(), dir)
		}
		return nil
	})
	step(sc, `^the system's temporary folder holds nothing of the transcription$`, func() error {
		entries, err := os.ReadDir(os.TempDir())
		if err != nil {
			return err
		}
		var left []string
		for _, e := range entries {
			left = append(left, e.Name())
		}
		if len(left) != 0 {
			return fmt.Errorf("the transcription left %v in the temporary folder", left)
		}
		return nil
	})
}
