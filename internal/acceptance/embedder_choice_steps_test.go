package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/adapters/yamlconfig"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Embedder choice steps (E38-10): the "Test" of an embedder and the consent
// and log line of a saved choice, on the Wails KnowledgeService of the
// semantic search settings steps (its Background builds the service).
//
// The probe and the clock are E38-10's KnowledgeDeps.Probe and
// KnowledgeDeps.Now, and the test is its KnowledgeService.TestEmbedder:
// these steps reach them by name, so that they compile before they exist
// and fail on their absence. The probe answers what the scenario tells it;
// what a real provider answers is the embedder package's.

// embedderChoiceWorld is the E38-10 part of a semantic search settings
// scenario.
type embedderChoiceWorld struct {
	missing map[string]string // the E38-10 dependencies KnowledgeDeps lacks, by field

	now time.Time

	probeDims int
	probeErr  error
	probes    []string // the JSON of the arguments of each probe, the context left out

	tested json.RawMessage
	err    error
}

// newEmbedderChoiceWorld fills the probe and the clock of deps, if
// KnowledgeDeps has them.
func newEmbedderChoiceWorld(deps *wails.KnowledgeDeps) *embedderChoiceWorld {
	w := &embedderChoiceWorld{now: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC), missing: map[string]string{}}
	v := reflect.ValueOf(deps).Elem()

	if f := v.FieldByName("Now"); !f.IsValid() {
		w.missing["Now"] = "wails.KnowledgeDeps has no Now, the clock that dates the consent"
	} else if f.Type() != reflect.TypeFor[func() time.Time]() {
		w.missing["Now"] = fmt.Sprintf("wails.KnowledgeDeps.Now is %s, want func() time.Time", f.Type())
	} else {
		f.Set(reflect.ValueOf(func() time.Time { return w.now }))
	}

	f := v.FieldByName("Probe")
	switch {
	case !f.IsValid():
		w.missing["Probe"] = "wails.KnowledgeDeps has no Probe, the probe of the Test"
	case f.Kind() != reflect.Func || f.Type().NumOut() != 2 || f.Type().Out(0).Kind() != reflect.Int ||
		f.Type().Out(1) != reflect.TypeFor[error]():
		w.missing["Probe"] = fmt.Sprintf("wails.KnowledgeDeps.Probe is %s, want a func returning (int, error)", f.Type())
	default:
		t := f.Type()
		f.Set(reflect.MakeFunc(t, func(args []reflect.Value) []reflect.Value {
			var kept []any
			for _, a := range args {
				if a.Type().Implements(reflect.TypeFor[context.Context]()) {
					continue
				}
				kept = append(kept, a.Interface())
			}
			raw, _ := json.Marshal(kept)
			w.probes = append(w.probes, string(raw))
			errOut := reflect.Zero(t.Out(1))
			if w.probeErr != nil {
				errOut = reflect.ValueOf(&w.probeErr).Elem()
			}
			return []reflect.Value{reflect.ValueOf(w.probeDims).Convert(t.Out(0)), errOut}
		}))
	}
	return w
}

// ready fails when KnowledgeDeps lacks the field the step needs.
func (w *embedderChoiceWorld) ready(field string) error {
	if m, ok := w.missing[field]; ok {
		return errors.New(m)
	}
	return nil
}

// knowledgeCall calls a method of wails.KnowledgeService by name, its error
// last. An argument whose type differs from the parameter's goes through
// JSON, as Wails sends it.
func knowledgeCall(svc *wails.KnowledgeService, name string, args ...any) ([]any, error) {
	m := reflect.ValueOf(svc).MethodByName(name)
	if !m.IsValid() {
		return nil, fmt.Errorf("wails.KnowledgeService has no method %s", name)
	}
	t := m.Type()
	if t.NumIn() != len(args) || t.NumOut() == 0 || t.Out(t.NumOut()-1) != reflect.TypeFor[error]() {
		return nil, fmt.Errorf("wails.KnowledgeService.%s is %s, the scenarios call it with %d arguments and expect an error last", name, t, len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		v := reflect.ValueOf(a)
		if v.Type().AssignableTo(t.In(i)) {
			in[i] = v
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", name, i, err)
		}
		p := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, p.Interface()); err != nil {
			return nil, fmt.Errorf("%s argument %d as %s: %w", name, i, t.In(i), err)
		}
		in[i] = p.Elem()
	}
	res := m.Call(in)
	out := make([]any, 0, len(res)-1)
	for _, r := range res[:len(res)-1] {
		out = append(out, r.Interface())
	}
	if e, _ := res[len(res)-1].Interface().(error); e != nil {
		return out, e
	}
	return out, nil
}

// choiceLog records the application log as JSON lines.
type choiceLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *choiceLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p) //nolint:wrapcheck // an in-memory buffer
}

func (l *choiceLog) records() ([]map[string]any, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(l.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var r map[string]any
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, fmt.Errorf("log line %q: %w", line, err)
		}
		out = append(out, r)
	}
	return out, nil
}

var (
	choiceLogs     *choiceLog
	choiceLogsPrev *slog.Logger
)

func initEmbedderChoice(sc *godog.ScenarioContext) {
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if choiceLogsPrev != nil {
			slog.SetDefault(choiceLogsPrev)
		}
		choiceLogs, choiceLogsPrev = nil, nil
		return ctx, nil
	})
	world := func() (*embedderChoiceWorld, error) {
		if ksv == nil || ksv.e38 == nil {
			return nil, errors.New("no settings: the Background declares them")
		}
		return ksv.e38, nil
	}

	step(sc, `^the application log is captured$`, func() error {
		choiceLogs = &choiceLog{}
		choiceLogsPrev = slog.Default()
		slog.SetDefault(slog.New(slog.NewJSONHandler(choiceLogs, &slog.HandlerOptions{Level: slog.LevelDebug})))
		return nil
	})
	// The clock of the scenario: the embedder's (E38-10) or the
	// transcription section's (E38-3), whichever the scenario declared.
	step(sc, `^the clock reads "([^"]+)"$`, func(at string) error {
		t, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("clock: %w", err)
		}
		if tsw != nil {
			tsw.now = t
			return nil
		}
		w, err := world()
		if err != nil {
			return err
		}
		w.now = t
		return nil
	})
	step(sc, `^the provider "([^"]+)" answers the probe with vectors of (\d+) values$`, func(_ string, dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.probeDims, w.probeErr = dims, nil
		return nil
	})

	test := func(ctx context.Context, view wails.KnowledgeEmbedderView) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.ready("Probe"); err != nil {
			return err
		}
		out, err := knowledgeCall(ksv.service, "TestEmbedder", ctx, view)
		w.err = err
		if err == nil {
			if len(out) != 1 {
				return fmt.Errorf("TestEmbedder returned %d values besides its error, want the test view", len(out))
			}
			if w.tested, err = json.Marshal(out[0]); err != nil {
				return fmt.Errorf("the test view is not JSON: %w", err)
			}
		}
		return nil
	}
	step(sc, `^the user tests the model "([^"]+)" of "([^"]+)", with no size given$`, func(ctx context.Context, model, provider string) error {
		return test(ctx, wails.KnowledgeEmbedderView{Provider: provider, Model: model})
	})
	step(sc, `^the user tests the model "([^"]+)" of "([^"]+)", with (\d+) dimensions$`, func(ctx context.Context, model, provider string, dims int) error {
		return test(ctx, wails.KnowledgeEmbedderView{Provider: provider, Model: model, Dimensions: dims})
	})

	step(sc, `^the test reports (\d+) dimensions$`, func(dims int) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil {
			return fmt.Errorf("the test failed: %s", described(w.err))
		}
		var view struct {
			Dimensions *int `json:"dimensions"`
		}
		if err := json.Unmarshal(w.tested, &view); err != nil || view.Dimensions == nil {
			return fmt.Errorf("the test view %s has no dimensions", w.tested)
		}
		if *view.Dimensions != dims {
			return fmt.Errorf("the test reports %d dimensions, want %d", *view.Dimensions, dims)
		}
		return nil
	})
	step(sc, `^the provider "([^"]+)" was probed (\d+) times?, for the model "([^"]+)"$`, func(provider string, n int, model string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if len(w.probes) != n {
			return fmt.Errorf("%d probes, want %d: %v", len(w.probes), n, w.probes)
		}
		for _, p := range w.probes {
			if !strings.Contains(p, `"`+provider+`"`) || !strings.Contains(p, `"`+model+`"`) {
				return fmt.Errorf("probe %s, want the provider %q and the model %q", p, provider, model)
			}
		}
		return nil
	})
	step(sc, `^the test is refused with the code "([^"]+)", expecting (\d+) and getting (\d+)$`, func(code, expected, actual string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err == nil {
			return fmt.Errorf("the test succeeded: %s", w.tested)
		}
		c, ok := errcode.As(w.err)
		if !ok || string(c.Code) != code {
			return fmt.Errorf("error %s, want the code %s", described(w.err), code)
		}
		if c.Params["expected"] != expected || c.Params["actual"] != actual {
			return fmt.Errorf("params %v, want expected=%s actual=%s", c.Params, expected, actual)
		}
		return nil
	})
	step(sc, `^the configuration file records the consent to the embedder on "([^"]+)"$`, func(ctx context.Context, at string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if err := w.ready("Now"); err != nil {
			return err
		}
		want, err := time.Parse(time.RFC3339, at)
		if err != nil {
			return fmt.Errorf("date: %w", err)
		}
		s, err := knowledgeReload(ctx)
		if err != nil {
			return err
		}
		f := reflect.ValueOf(s.Knowledge.Embedder).FieldByName("ConsentedAt")
		if !f.IsValid() {
			return errors.New("ports.KnowledgeEmbedder has no ConsentedAt")
		}
		got, ok := f.Interface().(time.Time)
		if !ok {
			return fmt.Errorf("ports.KnowledgeEmbedder.ConsentedAt is %s, want time.Time", f.Type())
		}
		if !got.Equal(want) {
			return fmt.Errorf("consent dated %v, want %v (embedder %+v)", got, want, s.Knowledge.Embedder)
		}
		return nil
	})
	step(sc, `^the application log records (\d+) provider choice changes? of "([^"]+)" from "([^"]+)" to "([^"]+)"$`, func(n int, capability, from, to string) error {
		if choiceLogs == nil {
			return errors.New("the application log is not captured")
		}
		records, err := choiceLogs.records()
		if err != nil {
			return err
		}
		var changes []map[string]any
		for _, r := range records {
			if r["msg"] == "provider choice changed" {
				changes = append(changes, r)
			}
		}
		if len(changes) != n {
			return fmt.Errorf("%d provider choice changes logged, want %d: %v", len(changes), n, records)
		}
		for _, r := range changes {
			if r["capability"] != capability || r["from"] != from || r["to"] != to {
				return fmt.Errorf("logged %v, want capability=%s from=%s to=%s", r, capability, from, to)
			}
		}
		return nil
	})
}

// knowledgeReload reads the configuration file of the settings scenario
// again, as Kleia does at start.
func knowledgeReload(ctx context.Context) (ports.Settings, error) {
	if ksv == nil {
		return ports.Settings{}, errors.New("no settings: the Background declares them")
	}
	s, err := yamlconfig.New(filepath.Join(ksv.dir, "config.yaml")).Load(ctx)
	if err != nil {
		return ports.Settings{}, fmt.Errorf("loading the file: %w", err)
	}
	return s, nil
}
