package coderun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// The files of a run (ADR 0087, "The tool: code.run"): the inputs are read
// as files.read reads them and copied under /in; the outputs the code
// writes under /out are staged for the conversation, by handle, until a
// write tool writes them.

// maxNameAttempts bounds the names a duplicate input tries under /in.
const maxNameAttempts = 999

// TargetKinds implements command.Targeter: a run is bounded by the folders
// of its inputs (ADR 0079).
func (handler *Handler) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetFolders}
}

// Targets implements command.Targeter: the inputs, resolved as Run resolves
// them. A run without inputs touches no folder.
func (handler *Handler) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	var input codeInput
	if err := json.Unmarshal(args, &input); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", Name, command.ErrInvalidArgs)
	}
	if handler.files == nil || len(input.Inputs) == 0 {
		return ports.Targets{Folders: []string{}}, nil
	}
	return handler.files.ReadTargets(input.Inputs), nil
}

// inputSet are the inputs of a run, read.
type inputSet struct {
	files []ports.CodeFile
	// paths are the resolved paths, in the order of files.
	paths []string
	// downloaded: an input came from the Internet.
	downloaded bool
	// sources are the taint sources the inputs bring.
	sources []ports.TaintSource
}

// external tells whether an input brings external content.
func (inputs inputSet) external() bool {
	return inputs.downloaded || len(inputs.sources) > 0
}

// readInputs reads every input, within the allowed folders and the caps. A
// duplicate file name gets the next free name, "data (2).csv".
func (handler *Handler) readInputs(ctx context.Context, paths []string) (inputSet, error) {
	var inputs inputSet
	if len(paths) == 0 {
		return inputs, nil
	}
	if handler.files == nil {
		return inputSet{}, fmt.Errorf("%s: this run cannot take files: %w", Name, command.ErrInvalidArgs)
	}
	var total int64
	taken := map[string]bool{}
	for _, path := range paths {
		loaded, err := handler.files.Load(ctx, path, InputFileBytes)
		if errors.Is(err, files.ErrTooLarge) {
			return inputSet{}, inputTooLarge(path, InputFileBytes, "a file", err)
		}
		if err != nil {
			return inputSet{}, fmt.Errorf("%s: %w", Name, err)
		}
		total += int64(len(loaded.Data))
		if total > InputBytes {
			return inputSet{}, inputTooLarge(path, InputBytes, "all the inputs together", nil)
		}
		name, err := freeName(filepath.Base(loaded.Path), taken)
		if err != nil {
			return inputSet{}, err
		}
		inputs.files = append(inputs.files, ports.CodeFile{Name: name, Data: loaded.Data})
		inputs.paths = append(inputs.paths, loaded.Path)
		inputs.downloaded = inputs.downloaded || loaded.Downloaded
		for _, source := range loaded.Sources {
			if !slices.Contains(inputs.sources, source) {
				inputs.sources = append(inputs.sources, source)
			}
		}
	}
	return inputs, nil
}

func inputTooLarge(path string, limit int64, what string, cause error) error {
	mib := strconv.FormatInt(limit>>20, 10)
	coded := errcode.Wrap(errcode.CodeInputTooLarge, cause, "name", filepath.Base(path), "mib", mib)
	return fmt.Errorf("%s: %s is too large: a run reads at most %s MiB for %s; nothing ran: %w", Name, path, mib, what, coded)
}

// freeName is the first name under /in that no earlier input took.
func freeName(name string, taken map[string]bool) (string, error) {
	for attempt := 1; attempt <= maxNameAttempts; attempt++ {
		candidate := artifact.Candidate(name, attempt)
		if !taken[candidate] {
			taken[candidate] = true
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%s: too many inputs named %s: %w", Name, name, command.ErrInvalidArgs)
}

// text tells the model where the inputs are, when there are any.
func (inputs inputSet) text() string {
	if len(inputs.files) == 0 {
		return ""
	}
	lines := make([]string, 0, len(inputs.files))
	for index, file := range inputs.files {
		lines = append(lines, fmt.Sprintf("/in/%s: %s", file.Name, inputs.paths[index]))
	}
	return "\n[inputs]\n" + strings.Join(lines, "\n") + "\n"
}

// journal adds the input paths to the facts: never their content.
func (inputs inputSet) journal(facts map[string]string) {
	if len(inputs.paths) > 0 {
		facts["inputs"] = strings.Join(inputs.paths, "\n")
	}
}

// checkOutputs refuses an output that is not a plain file name, or twice
// the same.
func (handler *Handler) checkOutputs(names []string) error {
	if len(names) > 0 && (handler.files == nil || handler.staged == nil) {
		return fmt.Errorf("%s: this run cannot return files: %w", Name, command.ErrInvalidArgs)
	}
	seen := map[string]bool{}
	for _, name := range names {
		if name == "." || name == ".." || strings.ContainsAny(name, `/\`) || strings.TrimSpace(name) != name || name == "" {
			return fmt.Errorf("%s: the output %q is a file name under /out, such as \"summary.xlsx\", not a path: %w",
				Name, name, command.ErrInvalidArgs)
		}
		if seen[name] {
			return fmt.Errorf("%s: the output %q is named twice: %w", Name, name, command.ErrInvalidArgs)
		}
		seen[name] = true
	}
	return nil
}

// stagedFile is an output of the run, held under its handle.
type stagedFile struct {
	handle string
	file   ports.CodeFile
}

// producedSet are the outputs of a run.
type producedSet struct {
	staged []stagedFile
	// missing are the outputs named that the code did not write.
	missing []string
	// unnamed are the files left in /out without being named: dropped.
	unnamed []string
}

// produced checks the files the engine read back: only the named ones, at
// most once each, within the cap of all outputs together.
func (handler *Handler) produced(request ports.CodeRun, result ports.CodeResult) (producedSet, error) {
	var set producedSet
	byName := map[string]ports.CodeFile{}
	var total int64
	for _, file := range result.Files {
		if !slices.Contains(request.Outputs, file.Name) {
			set.unnamed = append(set.unnamed, file.Name)
			continue
		}
		if _, ok := byName[file.Name]; ok {
			continue
		}
		byName[file.Name] = file
		total += int64(len(file.Data))
	}
	if handler.limits.OutputBytes > 0 && total > handler.limits.OutputBytes {
		return producedSet{}, handler.outputTooLarge()
	}
	for _, name := range request.Outputs {
		file, ok := byName[name]
		if !ok {
			set.missing = append(set.missing, name)
			continue
		}
		set.staged = append(set.staged, stagedFile{handle: ports.StagedHandle(request.ID, name), file: file})
	}
	for _, name := range result.Unnamed {
		if !slices.Contains(set.unnamed, name) && !slices.Contains(request.Outputs, name) {
			set.unnamed = append(set.unnamed, name)
		}
	}
	slices.Sort(set.unnamed)
	return set, nil
}

func (handler *Handler) outputTooLarge() error {
	mib := strconv.FormatInt(handler.limits.OutputBytes>>20, 10)
	return fmt.Errorf("%s: the files the code wrote under /out are over the %s MiB a run may return; none was kept; write smaller files: %w",
		Name, mib, errcode.New(errcode.CodeOutputTooLarge, "mib", mib))
}

// stage keeps the outputs for the conversation of the call.
func (handler *Handler) stage(conversation ports.ConversationID, set producedSet) {
	for _, staged := range set.staged {
		handler.staged.Put(conversation, staged.handle, staged.file)
	}
}

// text tells the model the handles of the outputs, what was not written,
// and what was dropped.
func (set producedSet) text() string {
	var builder strings.Builder
	if len(set.staged) > 0 {
		builder.WriteString("\n[files]\n")
		for _, staged := range set.staged {
			fmt.Fprintf(&builder, "%s: %s, %d bytes\n", staged.file.Name, staged.handle, len(staged.file.Data))
		}
		builder.WriteString("Held for this conversation, not on the user's disk: write one with files.create or artifact.create, " +
			"giving its handle as from.\n")
	}
	if len(set.missing) > 0 {
		builder.WriteString("\n[not written]\nThe code wrote no " + strings.Join(set.missing, ", ") + " under /out.\n")
	}
	if len(set.unnamed) > 0 {
		builder.WriteString("\n[dropped]\nLeft in /out without being named in outputs, so dropped: " + strings.Join(set.unnamed, ", ") + ".\n")
	}
	return builder.String()
}

// view is the outputs as the block shows them: name and size only.
func (set producedSet) view() []ViewFile {
	if len(set.staged) == 0 {
		return nil
	}
	view := make([]ViewFile, 0, len(set.staged))
	for _, staged := range set.staged {
		view = append(view, ViewFile{Name: staged.file.Name, Size: int64(len(staged.file.Data))})
	}
	return view
}

// journal adds the outputs, by name and size, to the facts: never their
// content.
func (set producedSet) journal(facts map[string]string) {
	if len(set.staged) > 0 {
		lines := make([]string, 0, len(set.staged))
		for _, staged := range set.staged {
			lines = append(lines, fmt.Sprintf("%s (%d bytes)", staged.file.Name, len(staged.file.Data)))
		}
		facts["outputs"] = strings.Join(lines, "\n")
	}
	if len(set.unnamed) > 0 {
		facts["dropped"] = strings.Join(set.unnamed, "\n")
	}
}
