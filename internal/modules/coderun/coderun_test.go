package coderun_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/coderun"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/codetest"
)

func run(t *testing.T, handler *coderun.Handler, ctx context.Context, code string) (command.Output, error) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"code": code})
	if err != nil {
		t.Fatal(err)
	}
	return handler.Run(ctx, args)
}

func answering(result ports.CodeResult, err error) *codetest.Engine {
	return &codetest.Engine{Answer: func(ports.CodeRun) (ports.CodeResult, error) { return result, err }}
}

func TestTheModelReadsWhatTheCodePrintedAndItsResult(t *testing.T) {
	engine := answering(ports.CodeResult{Outcome: ports.CodeOK, Output: "rows: 3\n", Value: "42"}, nil)
	output, err := run(t, coderun.New(engine), context.Background(), "print('rows: 3')\n6 * 7")
	if err != nil {
		t.Fatal(err)
	}
	if output.Text != "[output]\nrows: 3\n\n[result]\n42\n" {
		t.Fatalf("text %q", output.Text)
	}
	var view coderun.View
	if err := json.Unmarshal(output.Data, &view); err != nil {
		t.Fatal(err)
	}
	if view.Code != "print('rows: 3')\n6 * 7" || view.Value != "42" || view.Outcome != ports.CodeOK {
		t.Fatalf("view %+v", view)
	}
	// The journal keeps facts about the code, never what it printed.
	if len(output.Journal) != 3 || output.Journal["outcome"] != "ok" || len(output.Journal["code_sha256"]) != 64 ||
		output.Journal["code_bytes"] != strconv.Itoa(len(view.Code)) {
		t.Fatalf("journal %v", output.Journal)
	}
}

func TestAnExceptionIsAResultTheModelReads(t *testing.T) {
	engine := answering(ports.CodeResult{Outcome: ports.CodeError, Error: "ModuleNotFoundError: No module named 'requests'"}, nil)
	output, err := run(t, coderun.New(engine), context.Background(), "import requests")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.Text, "[error]\nModuleNotFoundError: No module named 'requests'") {
		t.Fatalf("text %q", output.Text)
	}
}

func TestACodeThatPrintsNothingSaysSo(t *testing.T) {
	output, err := run(t, coderun.New(&codetest.Engine{}), context.Background(), "x = 1")
	if err != nil {
		t.Fatal(err)
	}
	if output.Text != "The code ran and printed nothing." {
		t.Fatalf("text %q", output.Text)
	}
}

func TestEachRunGetsTheCapsAndTheConversation(t *testing.T) {
	engine := &codetest.Engine{}
	if _, err := run(t, coderun.New(engine), context.Background(), "1"); err != nil {
		t.Fatal(err)
	}
	runs := engine.Runs()
	if len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}
	limits := runs[0].Limits
	if limits.Time != coderun.RunTime || limits.HeapBytes != coderun.HeapBytes || limits.TextBytes != coderun.TextBytes {
		t.Fatalf("limits %+v", limits)
	}
	if runs[0].ID == "" || runs[0].Code != "1" {
		t.Fatalf("run %+v", runs[0])
	}
}

func TestACapEndsTheCallWithItsCode(t *testing.T) {
	cases := []struct {
		result ports.CodeResult
		code   errcode.Code
		param  string
		value  string
		text   string
	}{
		{ports.CodeResult{Outcome: ports.CodeTimeout, Output: "step 1\n"}, errcode.CodeTimeout, "seconds", "120", "it printed:\nstep 1"},
		{ports.CodeResult{Outcome: ports.CodeMemory, Error: "MemoryError"}, errcode.CodeMemory, "mib", "1024", "it printed:\nMemoryError"},
		{ports.CodeResult{Outcome: ports.CodeOutputLimit}, errcode.CodeOutputLimit, "kib", "64", "print less"},
		{ports.CodeResult{Outcome: ports.CodeTimeout}, errcode.CodeTimeout, "seconds", "120", "it printed nothing"},
	}
	for _, test := range cases {
		_, err := run(t, coderun.New(answering(test.result, nil)), context.Background(), "x")
		coded, ok := errcode.As(err)
		if !ok || coded.Code != test.code || coded.Params[test.param] != test.value {
			t.Fatalf("%s: error %v", test.result.Outcome, err)
		}
		if !strings.Contains(err.Error(), test.text) {
			t.Fatalf("%s: the model reads %q", test.result.Outcome, err.Error())
		}
	}
}

func TestAnUnknownOutcomeFails(t *testing.T) {
	_, err := run(t, coderun.New(answering(ports.CodeResult{Outcome: "exploded"}, nil)), context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "exploded") {
		t.Fatalf("error %v", err)
	}
}

func TestNoEngineIsACodeTheModelReads(t *testing.T) {
	_, err := run(t, coderun.New(answering(ports.CodeResult{}, ports.ErrCodeEngineUnavailable)), context.Background(), "x")
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.CodeEngineUnavailable || !strings.Contains(err.Error(), "do the work without it") {
		t.Fatalf("error %v", err)
	}
}

func TestAnEngineFailureIsReturned(t *testing.T) {
	_, err := run(t, coderun.New(answering(ports.CodeResult{}, context.DeadlineExceeded)), context.Background(), "x")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error %v", err)
	}
}

func TestEmptyCodeIsInvalid(t *testing.T) {
	_, err := run(t, coderun.New(&codetest.Engine{}), context.Background(), "  \n")
	if !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("error %v", err)
	}
	if _, err := coderun.New(&codetest.Engine{}).Run(context.Background(), json.RawMessage(`[]`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Fatalf("error %v", err)
	}
}

func TestTheRunsOfAMessageAreCapped(t *testing.T) {
	engine := &codetest.Engine{}
	handler := coderun.New(engine).WithLimits(ports.CodeLimits{Time: time.Second}, 2)
	ctx := ports.WithMessageBudget(context.Background())
	for range 2 {
		if _, err := run(t, handler, ctx, "1"); err != nil {
			t.Fatal(err)
		}
	}
	_, err := run(t, handler, ports.WithMessageBudget(ctx), "1")
	coded, ok := errcode.As(err)
	if !ok || coded.Code != errcode.CodeRunsExhausted || coded.Params["max"] != "2" {
		t.Fatalf("error %v", err)
	}
	if len(engine.Runs()) != 2 {
		t.Fatalf("%d runs reached the engine", len(engine.Runs()))
	}
	if _, err := run(t, handler, ports.WithMessageBudget(context.Background()), "1"); err != nil {
		t.Fatalf("a new message: %v", err)
	}
}

func TestTheSpecTellsTheLibrariesAndTheCaps(t *testing.T) {
	spec := coderun.New(&codetest.Engine{}).Spec()
	for _, want := range []string{"pandas", "python-pptx", "no network", "120 s", "1024 MiB", "64 KiB", "10 runs",
		"openpyxl", "=SUM(B2:B9)", "/in/<name>", "charts, images and pivot tables"} {
		if !strings.Contains(spec.Description, want) {
			t.Fatalf("the description lacks %q: %s", want, spec.Description)
		}
	}
	if spec.StopGrace <= 0 {
		t.Fatal("a stopped call would answer before its interpreter is destroyed")
	}
	if spec.Timeout <= coderun.RunTime {
		t.Fatalf("timeout %s leaves no room to start an interpreter", spec.Timeout)
	}
	effects := coderun.New(&codetest.Engine{}).Effects()
	if effects.Impact != command.ReadOnly || effects.Output != command.Trusted {
		t.Fatalf("effects %+v", effects)
	}
	if rules := coderun.Defaults(); len(rules) != 1 || rules[0].Pattern != coderun.Name || rules[0].Level != ports.LevelAuto {
		t.Fatalf("defaults %+v", rules)
	}
}
