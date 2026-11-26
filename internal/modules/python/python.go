// Package python is the Python tool (E13-14, ADR 0077): a script the model
// writes, run in CPython compiled to WASI inside Kleia.
//
// The script has the standard library only, no folder of the computer and
// no network: only a private /tmp, whose files are discarded at the end,
// which the model is told in one line. It stops at 256 MiB of memory and at
// the time limit of the call, and the user can stop it. It runs on its own
// and its output does not taint the conversation: the script is the
// model's, and reads nothing from outside. The journal keeps the script,
// its exit code and the size of its output.
//
// The module knows the runtime through ports.PythonRuntime only: it never
// imports wazero.
package python

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/cli"
	"github.com/easycraft/kleia/internal/modules/module"
	"github.com/easycraft/kleia/internal/ports"
)

// Names.
const (
	ID      = "python"
	RunName = ID + ".run"
)

// Limits of a script.
const (
	MaxScript = 32 << 10
	Timeout   = 60 * time.Second
	MaxOutput = ports.DefaultMaxOutput
)

// discarded is the line that tells the model its scratch files are gone.
const discarded = "[The files the script wrote in /tmp were discarded.]\n"

// Manifest is the module: disabled by default, not privileged (it runs no
// program of the computer).
func Manifest() module.Manifest {
	return module.Manifest{
		ID: ID, Version: "1",
		Description:   "Runs a Python script the assistant writes, inside Kleia, with no access to your files or the network.",
		ConfigSchema:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		DefaultConfig: json.RawMessage(`{}`),
	}
}

// Defaults are the tool's levels: a script runs on its own.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{{Pattern: RunName, Level: ports.LevelAuto}}
}

// Deps are the tool's dependencies.
type Deps struct {
	Runtime ports.PythonRuntime
	// Timeout replaces the time limit of a call when non-zero (tests);
	// zero: Timeout.
	Timeout time.Duration
}

// Tool is python.run.
type Tool struct{ deps Deps }

// New returns the tool.
func New(d Deps) *Tool { return &Tool{deps: d} }

type input struct {
	Script string `json:"script"`
}

// Spec implements command.Handler.
func (t *Tool) Spec() command.Spec {
	schema := fmt.Sprintf(`{
  "type": "object",
  "required": ["script"],
  "properties": {
    "script": {"type": "string", "minLength": 1, "maxLength": %d, "description": "The Python script to run; print what the answer needs."}
  },
  "additionalProperties": false
}`, MaxScript)
	timeout := Timeout
	if t.deps.Timeout > 0 {
		timeout = t.deps.Timeout
	}
	return command.Spec{
		Name: RunName,
		Description: "Run a Python 3 script and get what it prints. Prefer this to bash for calculations and data processing. " +
			"No network; standard library only (csv, json, statistics, decimal, fractions, datetime, re); no folder of the " +
			"computer: only a scratch /tmp, discarded when the script ends. Stops at 256 MiB of memory and after 60 s. " +
			"time.sleep returns at once and does not wait.",
		InputSchema: json.RawMessage(schema), Timeout: timeout,
	}
}

// Effects implements command.Handler: a script changes nothing outside its
// run, and its output comes from the model's own script.
func (t *Tool) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// Run implements command.Handler.
func (t *Tool) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var in input
	if err := json.Unmarshal(args, &in); err != nil {
		return command.Output{}, fmt.Errorf("python: %w", command.ErrInvalidArgs)
	}
	res, err := t.deps.Runtime.Run(ctx, ports.PythonRun{Script: in.Script, Scratch: true, MaxOutput: MaxOutput})
	if err != nil {
		if errors.Is(err, ports.ErrPythonMemoryLimit) {
			return command.Output{}, fmt.Errorf("the script needed more than %d MiB of memory: %w", ports.PythonMemoryLimitMiB,
				errcode.Wrap(errcode.PythonMemoryLimit, err, "limit", strconv.Itoa(ports.PythonMemoryLimitMiB)))
		}
		return command.Output{}, fmt.Errorf("python: %w", err)
	}
	text := cli.Format(ports.ProcessResult{ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr, Truncated: res.Truncated})
	if res.ScratchWritten {
		text += discarded
	}
	return command.Output{
		Text: text,
		Journal: map[string]string{
			"script": in.Script, "exit_code": strconv.Itoa(res.ExitCode),
			"output_bytes": strconv.Itoa(len(res.Stdout) + len(res.Stderr)),
		},
	}, nil
}
