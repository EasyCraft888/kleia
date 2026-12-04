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
	"github.com/easycraft/kleia/internal/modules/files"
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
	// InputFileBytes is the largest input file.
	InputFileBytes = 20 << 20
	// InputBytes is all the inputs of a run together.
	InputBytes = 50 << 20
	// OutputBytes is all the outputs of a run together.
	OutputBytes = 50 << 20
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
    "code": {"type": "string", "minLength": 1, "description": "Python 3 source. What it prints and the value of its last expression are returned."},
    "inputs": {
      "type": "array",
      "items": {"type": "string", "minLength": 1},
      "description": "Files of the user the code reads, by path (absolute, or relative to the first allowed folder). The code finds a copy of each under /in/<file name>; a second file of the same name becomes /in/<stem> (2).<extension>."
    },
    "outputs": {
      "type": "array",
      "items": {"type": "string", "minLength": 1},
      "description": "Names (not paths) of the files the code writes under /out, e.g. \"summary.xlsx\". Each one written is returned as a handle to write it with files.create or artifact.create (from)."
    }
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
	// files reads the inputs as files.read does; staged keeps the outputs.
	// Without them (New alone), a run takes no file.
	files  *files.Deps
	staged ports.StagedFiles
}

var (
	_ command.Targeter  = (*Handler)(nil)
	_ command.Describer = (*Handler)(nil)
)

// New creates the tool over an engine, with the caps of ADR 0087.
func New(engine ports.CodeEngine) *Handler {
	return &Handler{
		engine: engine,
		limits: ports.CodeLimits{Time: RunTime, HeapBytes: HeapBytes, TextBytes: TextBytes, OutputBytes: OutputBytes},
		runs:   RunsPerMessage,
	}
}

// WithFiles lets runs take files: the inputs read through the files tools'
// guard, download detector and artifact origins (filesDeps), the outputs
// staged in staged for the conversation of the call.
func (handler *Handler) WithFiles(filesDeps files.Deps, staged ports.StagedFiles) *Handler {
	handler.files, handler.staged = &filesDeps, staged
	return handler
}

// WithLimits replaces the caps (tests).
func (handler *Handler) WithLimits(limits ports.CodeLimits, runsPerMessage int) *Handler {
	handler.limits, handler.runs = limits, runsPerMessage
	return handler
}

// spreadsheetGuide teaches the spreadsheet flow (F7-7, ADR 0088 "The Office
// kinds"): openpyxl, typed cells, formulas the application recalculates, and a
// change through inputs and artifact.update.
const spreadsheetGuide = "Spreadsheets: build them with openpyxl; several sheets are fine. " +
	"Write numbers as numbers and dates as datetime values, never as text. " +
	"Write formulas as formulas, e.g. ws[\"B10\"] = \"=SUM(B2:B9)\" or \"='Other sheet'!B10\": " +
	"the user's spreadsheet application computes them when it opens the file (openpyxl stores no computed value). " +
	"Set number formats (cell.number_format) for amounts, percentages and dates. " +
	"Save to /out/<name>.xlsx, name it in outputs, then write it with artifact.create, giving the handle as from; " +
	"Kleia shows no preview of it. " +
	"To change a spreadsheet, give its path in inputs, load /in/<name> with openpyxl.load_workbook, change it " +
	"(insert_rows and delete_rows do not shift formulas: rewrite the formulas that cover the moved rows), " +
	"save to /out/<name> and write it with artifact.update, from the handle. " +
	"openpyxl drops the charts, images and pivot tables it did not create: " +
	"when the workbook may hold some the user added in their application, warn them before changing it. "

// Spec implements command.Handler.
func (handler *Handler) Spec() command.Spec {
	return command.Spec{
		Name: Name,
		Description: "Run Python 3 code to compute: arithmetic, statistics, data processing, charts, spreadsheets, documents. " +
			"Each call starts a fresh interpreter: nothing is kept from one call to the next. " +
			"There is no network and no shell. The code sees no file of the user's computer, only copies of the inputs, under /in. " +
			"A file the code writes under /out and names in outputs comes back as a handle, run:<run id>/<name>, held for this conversation: " +
			"nothing is written to the user's disk until you write it with files.create or artifact.create, giving the handle as from. " +
			"A file left in /out without being named is dropped. " +
			fmt.Sprintf("Inputs: at most %d MiB a file and %d MiB together; outputs: at most %d MiB together. ",
				InputFileBytes>>20, InputBytes>>20, handler.limits.OutputBytes>>20) +
			"Available libraries: " + strings.Join(Libraries, ", ") + " and the standard library; nothing can be installed. " +
			documentGuide +
			presentationGuide +
			"Use print() for intermediate values; the value of the last expression is returned too. " +
			spreadsheetGuide +
			fmt.Sprintf("A run is stopped after %d s, %d MiB of memory or %d KiB of text, and at most %d runs are allowed per message.",
				int(handler.limits.Time.Seconds()), handler.limits.HeapBytes>>20, handler.limits.TextBytes>>10, handler.runs),
		InputSchema: json.RawMessage(inputSchema),
		Activity:    &command.Activity{},
		Timeout:     handler.limits.Time + startAllowance,
		// A stopped run's interpreter is destroyed before the call ends
		// (audit K-24): the engine confirms within its own grace.
		StopGrace: stopGrace,
	}
}

// Describe implements command.Describer: the description of Spec, then
// what the settings say of the default presentation template (F7-10), read
// again at each tool listing.
func (handler *Handler) Describe() string {
	return handler.Spec().Description + handler.templateNote()
}

// Effects implements command.Handler: a run changes nothing outside its
// interpreter. It reads the inputs as files.read does: a downloaded input
// raises the untrusted mark of the result, an artifact whose reading
// contaminates raises ports.SourceArtifact (ADR 0087, ADR 0088).
func (handler *Handler) Effects() command.Effects {
	return command.Effects{Impact: command.ReadOnly, Output: command.Trusted, Source: ports.SourceDownloadedFile}
}

// View is the structured result, for the thread's code block: never a
// file's content nor its handle (F11-5).
type View struct {
	Code    string            `json:"code"`
	Outcome ports.CodeOutcome `json:"outcome"`
	Output  string            `json:"output,omitempty"`
	Value   string            `json:"value,omitempty"`
	Error   string            `json:"error,omitempty"`
	// Inputs are the paths of the files read, as the call gave them.
	Inputs []string `json:"inputs,omitempty"`
	// Outputs are the files produced and staged, by name and size.
	Outputs []ViewFile `json:"outputs,omitempty"`
}

// ViewFile is a produced file as the block shows it.
type ViewFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Run implements command.Handler.
func (handler *Handler) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	input, err := parseInput(args)
	if err != nil {
		return command.Output{}, err
	}
	inputs, err := handler.readInputs(ctx, input.Inputs)
	if err != nil {
		return command.Output{}, err
	}
	if err := handler.checkOutputs(input.Outputs); err != nil {
		return command.Output{}, err
	}
	if !ports.TakeFromMessageBudget(ctx, Name, handler.runs) {
		return command.Output{}, fmt.Errorf("code.run: the %d runs allowed for this message are used; answer with what you have: %w",
			handler.runs, errcode.New(errcode.CodeRunsExhausted, "max", strconv.Itoa(handler.runs)))
	}
	invocation, _ := command.InvocationFrom(ctx)
	request := ports.CodeRun{
		ID: newID(), Conversation: invocation.Conversation, Code: input.Code, Limits: handler.limits,
		Inputs: inputs.files, Outputs: input.Outputs,
	}
	result, err := handler.engine.Run(ctx, request)
	if err != nil {
		if errors.Is(err, ports.ErrCodeEngineUnavailable) {
			return command.Output{}, fmt.Errorf("code.run: Python cannot run on this computer; do the work without it: %w",
				errcode.Wrap(errcode.CodeEngineUnavailable, err))
		}
		return command.Output{}, fmt.Errorf("code.run: %w", err)
	}
	if err := handler.capError(result, inputs.external()); err != nil {
		return command.Output{}, err
	}
	produced, err := handler.produced(request, result)
	if err != nil {
		return command.Output{}, err
	}
	handler.stage(invocation.Conversation, produced)
	journal := map[string]string{
		"code_sha256": digest(input.Code),
		"code_bytes":  strconv.Itoa(len(input.Code)),
		"outcome":     string(result.Outcome),
	}
	inputs.journal(journal)
	produced.journal(journal)
	view, err := json.Marshal(View{
		Code: input.Code, Outcome: result.Outcome, Output: result.Output, Value: result.Value, Error: result.Error,
		Inputs: input.Inputs, Outputs: produced.view(),
	})
	if err != nil {
		return command.Output{}, fmt.Errorf("code.run: %w", err)
	}
	return command.Output{
		Text: withFiles(modelText(result), inputs.text()+produced.text()), Data: view, Journal: journal,
		External: inputs.downloaded, Sources: inputs.sources,
	}, nil
}

// codeInput are the arguments of a call.
type codeInput struct {
	Code    string   `json:"code"`
	Inputs  []string `json:"inputs"`
	Outputs []string `json:"outputs"`
}

func parseInput(args json.RawMessage) (codeInput, error) {
	var input codeInput
	if err := json.Unmarshal(args, &input); err != nil || strings.TrimSpace(input.Code) == "" {
		return codeInput{}, fmt.Errorf("code.run: the code is missing: %w", command.ErrInvalidArgs)
	}
	return input, nil
}

// capError is the coded error of a run stopped by a cap, nil otherwise. Its
// text tells the model what it can still use of the run.
//
// A failed call carries no untrusted mark (the core keeps the output of a
// success only): when an input is external content, what the run printed
// is left out of the error.
func (handler *Handler) capError(result ports.CodeResult, external bool) error {
	printed := partial(result)
	if external {
		printed = "what it printed is not shown, as it may come from an input of external content"
	}
	switch result.Outcome {
	case ports.CodeTimeout:
		seconds := strconv.Itoa(int(handler.limits.Time.Seconds()))
		return fmt.Errorf("code.run: the run took longer than %s s and was stopped; %s: %w",
			seconds, printed, errcode.New(errcode.CodeTimeout, "seconds", seconds))
	case ports.CodeMemory:
		mib := strconv.FormatInt(handler.limits.HeapBytes>>20, 10)
		return fmt.Errorf("code.run: the run needed more than %s MiB of memory; work on smaller pieces; %s: %w",
			mib, printed, errcode.New(errcode.CodeMemory, "mib", mib))
	case ports.CodeOutputLimit:
		kib := strconv.Itoa(handler.limits.TextBytes >> 10)
		return fmt.Errorf("code.run: the run printed more than %s KiB and was stopped; print less: %w",
			kib, errcode.New(errcode.CodeOutputLimit, "kib", kib))
	case ports.CodeOutputTooLarge:
		return handler.outputTooLarge()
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

// withFiles appends the files of the run to its text, a line apart.
func withFiles(text, files string) string {
	if files == "" {
		return text
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text + files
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
