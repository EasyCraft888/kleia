// Package mailapptest is a fake mailapp.Bridge for the tests: it replays,
// for each script, the answer of a fixture, as the script prints it, and
// records every run with its JSON argument. No mail app runs.
package mailapptest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/easycraft/kleia/internal/modules/email/mailapp"
)

// Run is one run of a script: its name and the JSON it was given.
type Run struct {
	Script mailapp.Script
	In     json.RawMessage
}

// Bridge replays per-script answers.
type Bridge struct {
	mu      sync.Mutex
	answers map[mailapp.Script][]byte
	errs    map[mailapp.Script]error
	runs    []Run
}

var _ mailapp.Bridge = (*Bridge)(nil)

// New returns a bridge with no answer: every script fails until it is
// given one.
func New() *Bridge {
	return &Bridge{answers: map[mailapp.Script][]byte{}, errs: map[mailapp.Script]error{}}
}

// FromDir returns a bridge answering each script with the file
// <dir>/<script>.json, as the script prints it.
func FromDir(dir string) (*Bridge, error) {
	b := New()
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("mailapptest: %w", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // a fixture of the tests
		if err != nil {
			return nil, fmt.Errorf("mailapptest: %w", err)
		}
		b.answers[mailapp.Script(strings.TrimSuffix(filepath.Base(f), ".json"))] = data
	}
	return b, nil
}

// Answer sets what script s prints.
func (b *Bridge) Answer(s mailapp.Script, printed string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.answers[s] = []byte(printed)
	delete(b.errs, s)
}

// Fail makes script s fail with err, as the bridge reports it.
func (b *Bridge) Fail(s mailapp.Script, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.errs[s] = err
}

// Runs are the runs so far, in order.
func (b *Bridge) Runs() []Run {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.runs)
}

// Run implements mailapp.Bridge: in is recorded as JSON, then the script's
// error or answer is given. A context done is the app not answering.
func (b *Bridge) Run(ctx context.Context, s mailapp.Script, in any, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("mailapptest: %w", err)
	}
	b.mu.Lock()
	b.runs = append(b.runs, Run{Script: s, In: raw})
	answer, known := b.answers[s]
	failure := b.errs[s]
	b.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%w: %w", mailapp.ErrNoAnswer, ctx.Err())
	case failure != nil:
		return failure
	case !known:
		return errors.New("mailapptest: no answer for the script " + string(s))
	}
	return mailapp.Decode(answer, out) //nolint:wrapcheck // the bridge's errors
}
