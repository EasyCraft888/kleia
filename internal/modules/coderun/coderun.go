// Package coderun is the tool code.run: the model writes Python, Kleia
// runs it in a fresh interpreter with no disk, no network, no command and
// no access to Kleia, and returns what it printed, its result or its error
// (ADR 0087). The tool computes; it cannot call Kleia's tools.
package coderun

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// Name is the tool's name.
const Name = "code.run"

// The caps of ADR 0087.
const (
	// RunTime is the run time, interpreter start excluded.
	RunTime = 120 * time.Second
	// HeapBytes is the interpreter's memory.
	HeapBytes = 1 << 30
	// TextBytes is what a run returns as text: output, result and error.
	TextBytes = 64 << 10
	// RunsPerMessage is the number of runs in one user message, its
	// foreground sub-agents included (audit K-25).
	RunsPerMessage = 10
	// startAllowance covers starting an interpreter when none is ready,
	// and handing the result back.
	startAllowance = 60 * time.Second
	// stopGrace bounds the wait for a stopped run's interpreter to be
	// destroyed; above the engine's own (wails.CodeStopGrace).
	stopGrace = 5 * time.Second
)

// Libraries are the packages a run can import, bundled with the application
// (ADR 0087); the description tells the model.
var Libraries = []string{"numpy", "pandas", "matplotlib", "openpyxl", "XlsxWriter", "python-docx", "python-pptx", "lxml", "pillow"}

const inputSchema = `{
  "type": "object",
  "required": ["code"],
  "properties": {
    "code": {"type": "string", "minLength": 1, "description": "Python 3 source. What it prints and the value of its last expression are returned."}
  },
  "additionalProperties": false
}`

// Defaults are the core's default levels for the tool: a run reads and
// writes nothing outside its interpreter, so it runs on its own; a rule of
// the user overrides it.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{{Pattern: Name, Level: ports.LevelAuto}}
}

// Handler is the code.run tool.
type Handler struct {
	engine ports.CodeEngine
	limits ports.CodeLimits
	runs   int
}

// New creates the tool over an engine, with the caps of ADR 0087.
func New(engine ports.CodeEngine) *Handler {
	return &Handler{
		engine: engine,
		limits: ports.CodeLimits{Time: RunTime, HeapBytes: HeapBytes, TextBytes: TextBytes},
		runs:   RunsPerMessage,
	}
}

// WithLimits replaces the caps (tests).
func (handler *Handler) WithLimits(limits ports.CodeLimits, runsPerMessage int) *Handler {
	handler.limits, handler.runs = limits, runsPerMessage
	return handler
}

// Spec implements command.Handler.
func (handler *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name,
		Description: "Run Python 3 code to compute: arithmetic, statistics, data processing, charts. " +
			"Each call starts a fresh interpreter: nothing is kept from one call to the next. " +
			"There is no network, no file of the user's computer and no shell. " +
			"Available libraries: " + strings.Join(Libraries, ", ") + " and the standard library; nothing can be installed. " +
			"Use print() for intermediate values; the value of the last expression is returned too. " +
			fmt.Sprintf("A run is stopped after %d s, %d MiB of memory or %d KiB of text, and at most %d runs are allowed per message.",
				int(handler.limits.Time.Seconds()), handler.limits.HeapBytes>>20, handler.limits.TextBytes>>10, handler.runs),
		InputSchema: json.RawMessage(inputSchema),
		Timeout:     handler.limits.Time + startAllowance,
		// A stopped run's interpreter is destroyed before the call ends
		// (audit K-24): the engine confirms within its own grace.
		StopGrace: stopGrace,
	}
}

// Effects implements command.Handler: a run changes nothing outside its
// interpreter, and reads nothing the model did not write.
func (handler *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted}
}

// View is the structured result, for the thread's code block.
type View struct {
	Code    string            `json:"code"`
	Outcome ports.CodeOutcome `json:"outcome"`
	Output  string            `json:"output,omitempty"`
	Value   string            `json:"value,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// Run implements command.Handler.
func (handler *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var input struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(args, &input); err != nil || strings.TrimSpace(input.Code) == "" {
		return command.Output{}, fmt.Errorf("code.run: the code is missing: %w", command.ErrInvalidArgs)
	}
	if !ports.TakeFromMessageBudget(ctx, Name, handler.runs) {
		return command.Output{}, fmt.Errorf("code.run: the %d runs allowed for this message are used; answer with what you have: %w",
			handler.runs, errcode.New(errcode.CodeRunsExhausted, "max", strconv.Itoa(handler.runs)))
	}
	invocation, _ := command.InvocationFrom(ctx)
	result, err := handler.engine.Run(ctx, ports.CodeRun{
		ID: newID(), Conversation: invocation.Conversation, Code: input.Code, Limits: handler.limits,
	})
	if err != nil {
		if errors.Is(err, ports.ErrCodeEngineUnavailable) {
			return command.Output{}, fmt.Errorf("code.run: Python cannot run on this computer; do the work without it: %w",
				errcode.Wrap(errcode.CodeEngineUnavailable, err))
		}
		return command.Output{}, fmt.Errorf("code.run: %w", err)
	}
	if err := handler.capError(result); err != nil {
		return command.Output{}, err
	}
	journal := map[string]string{
		"code_sha256": digest(input.Code),
		"code_bytes":  strconv.Itoa(len(input.Code)),
		"outcome":     string(result.Outcome),
	}
	view, err := json.Marshal(View{Code: input.Code, Outcome: result.Outcome, Output: result.Output, Value: result.Value, Error: result.Error})
	if err != nil {
		return command.Output{}, fmt.Errorf("code.run: %w", err)
	}
	return command.Output{Text: modelText(result), Data: view, Journal: journal}, nil
}

// capError is the coded error of a run stopped by a cap, nil otherwise. Its
// text tells the model what it can still use of the run.
func (handler *Handler) capError(result ports.CodeResult) error {
	switch result.Outcome {
	case ports.CodeTimeout:
		seconds := strconv.Itoa(int(handler.limits.Time.Seconds()))
		return fmt.Errorf("code.run: the run took longer than %s s and was stopped; %s: %w",
			seconds, partial(result), errcode.New(errcode.CodeTimeout, "seconds", seconds))
	case ports.CodeMemory:
		mib := strconv.FormatInt(handler.limits.HeapBytes>>20, 10)
		return fmt.Errorf("code.run: the run needed more than %s MiB of memory; work on smaller pieces; %s: %w",
			mib, partial(result), errcode.New(errcode.CodeMemory, "mib", mib))
	case ports.CodeOutputLimit:
		kib := strconv.Itoa(handler.limits.TextBytes >> 10)
		return fmt.Errorf("code.run: the run printed more than %s KiB and was stopped; print less: %w",
			kib, errcode.New(errcode.CodeOutputLimit, "kib", kib))
	case ports.CodeOK, ports.CodeError:
		return nil
	default:
		return fmt.Errorf("code.run: unknown outcome %q", result.Outcome)
	}
}

// partial is what a stopped run printed before it stopped, for the model.
func partial(result ports.CodeResult) string {
	text := result.Output
	if result.Error != "" {
		text = strings.TrimSpace(text + "\n" + result.Error)
	}
	if text == "" {
		return "it printed nothing"
	}
	return "it printed:\n" + text
}

// modelText is the run as the model reads it.
func modelText(result ports.CodeResult) string {
	var builder strings.Builder
	section := func(title, body string) {
		if body == "" {
			return
		}
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString("[" + title + "]\n" + strings.TrimRight(body, "\n") + "\n")
	}
	section("output", result.Output)
	section("result", result.Value)
	section("error", result.Error)
	if builder.Len() == 0 {
		return "The code ran and printed nothing."
	}
	return builder.String()
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func newID() string {
	var buffer [12]byte
	_, _ = rand.Read(buffer[:])
	return hex.EncodeToString(buffer[:])
}
