package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// UpdateName is the tool that changes an existing artifact.
const UpdateName = "artifact.update"

// EscalationEditedOutside is the reason a change is confirmed one by one
// when the file no longer matches what Kleia last wrote: the user (or
// another program) edited it (ADR 0088, "Changing an artifact"). FileDetail
// names the file in the approval window.
const (
	EscalationEditedOutside = "artifact.edited_outside"
	FileDetail              = "file"
)

const updateSchema = `{
  "type": "object",
  "required": ["artifact"],
  "properties": {
    "artifact": {"type": "string", "minLength": 1, "description": "The artifact to change: the id of its card, or the absolute path of its file."},
    "replace": {
      "type": "object",
      "required": ["old", "new"],
      "properties": {
        "old": {"type": "string", "minLength": 1, "description": "The passage to replace, copied exactly from the page; it must occur exactly once."},
        "new": {"type": "string", "description": "What replaces it."}
      },
      "additionalProperties": false,
      "description": "A targeted change of a page. Give one of replace, content and from."
    },
    "content": {"type": "string", "description": "The whole new page, for a rewrite. Give one of replace, content and from."},
    "from": {"type": "string", "minLength": 1, "description": "The handle of a file code.run produced, \"run:<run id>/<name>\", of the artifact's kind: it replaces the whole file. The only way to change a spreadsheet, document or presentation. Give one of replace, content and from."},
    "beside": {"type": "boolean", "description": "Write the result as a new page next to the file and leave the file as it is. Default false: the file is changed in place."}
  },
  "additionalProperties": false
}`

// Update is the artifact.update tool.
type Update struct {
	deps Deps
}

var (
	_ command.Targeter  = (*Update)(nil)
	_ command.Escalator = (*Update)(nil)
)

type updateInput struct {
	Artifact string   `json:"artifact"`
	Replace  *passage `json:"replace"`
	Content  *string  `json:"content"`
	From     string   `json:"from"`
	Beside   bool     `json:"beside"`
}

type passage struct {
	Old string `json:"old"`
	New string `json:"new"`
}

// target is the artifact a change applies to: its file, resolved and
// checked by the guard, and its record (nil in incognito, where none is
// read or kept).
type target struct {
	path   string
	kind   ports.ArtifactKind
	record *ports.Artifact
}

// updateSpreadsheetGuide teaches a spreadsheet change (F7-7, ADR 0088 "The
// Office kinds").
const updateSpreadsheetGuide = "To change a spreadsheet: call code.run with the artifact's path in inputs, " +
	"load /in/<name> with openpyxl, save it to /out and name it in outputs, then give the handle as from. " +
	"openpyxl drops the charts, images and pivot tables added in the user's application: warn the user when the workbook may hold some. "

// Spec implements command.Handler.
func (update *Update) Spec() command.Spec {
	return command.Spec{
		Name: UpdateName,
		Description: "Change a web page made with artifact.create: the same file is rewritten and the user's card follows it. " +
			"Name the page by the id of its card or the absolute path of its file. " +
			"For a targeted change, give replace: a passage copied exactly from the page, which must occur once, and its replacement; " +
			"add context to the passage when it occurs more than once. For a rewrite, give the whole new page as content. " +
			"The same rules as a new page apply: no script, style sheet, font, image or frame loaded from the network. " +
			"To replace a whole artifact with a file code.run produced (the only way to change a spreadsheet, document or presentation), " +
			"give its handle as from; it must be of the artifact's kind. " +
			updateSpreadsheetGuide +
			updateDocumentGuide +
			updatePresentationGuide +
			"If the user edited the file since Kleia wrote it, they are asked first and may have the change written as a new file beside it.",
		InputSchema: json.RawMessage(updateSchema),
		Activity:    &command.Activity{Object: "artifact"},
	}
}

// Effects implements command.Handler.
func (update *Update) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// TargetKinds implements command.Targeter: bounded by folders (ADR 0079).
func (update *Update) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetFolders}
}

// Targets implements command.Targeter: the folder of the file changed, or
// written beside.
func (update *Update) Targets(ctx context.Context, args json.RawMessage) (ports.Targets, error) {
	input, err := parseUpdate(args)
	if err != nil {
		return ports.Targets{}, err
	}
	found, err := update.resolve(ctx, input)
	if err != nil {
		return ports.Targets{}, err
	}
	return ports.Targets{Folders: []string{filepath.Dir(found.path)}}, nil
}

// Escalate implements command.Escalator. A file that no longer matches what
// Kleia last wrote was edited outside Kleia: changing it in place is
// confirmed, naming the file. A resulting page that holds script, from a
// contaminated conversation, is confirmed as a new one is (ADR 0088). A
// change that cannot be made escalates nothing: Run reports why. The State
// is the fingerprint of the file as read, even without a reason: the core
// compares it just before Run, so a file saved while the confirmation
// waited is not overwritten (F7-11).
func (update *Update) Escalate(ctx context.Context, args json.RawMessage) (command.Escalation, error) {
	input, err := parseUpdate(args)
	if err != nil {
		return command.Escalation{}, err
	}
	found, err := update.resolve(ctx, input)
	if err != nil {
		return command.Escalation{}, nil //nolint:nilerr // Run fails on the same resolution, with its code
	}
	current, err := os.ReadFile(found.path) // #nosec G304 -- the path passed fsguard
	if err != nil {
		return command.Escalation{}, nil //nolint:nilerr // Run fails on the same read, with its code
	}
	escalation := command.Escalation{Details: map[string]string{}, State: artifact.Hash(current)}
	if found.record != nil && !input.Beside && artifact.Hash(current) != found.record.Hash {
		escalation.Reasons = append(escalation.Reasons, EscalationEditedOutside)
		escalation.Details[FileDetail] = filepath.Base(found.path)
	}
	invocation, _ := command.InvocationFrom(ctx)
	if invocation.Contaminated && found.kind == ports.ArtifactPage {
		if result, err := update.result(ctx, found, current, input); err == nil {
			if scripts := artifact.Scripts(string(result)); len(scripts) > 0 {
				escalation.Reasons = append(escalation.Reasons, EscalationPageHasScript, EscalationConversationContaminated)
				escalation.Details[ScriptDetail] = strings.Join(scripts, ", ")
			}
		}
	}
	if len(escalation.Reasons) == 0 {
		return command.Escalation{State: escalation.State}, nil
	}
	return escalation, nil
}

// Run implements command.Handler.
func (update *Update) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	input, err := parseUpdate(args)
	if err != nil {
		return command.Output{}, err
	}
	found, err := update.resolve(ctx, input)
	if err != nil {
		return command.Output{}, err
	}
	current, err := os.ReadFile(found.path) // #nosec G304 -- the path passed fsguard
	if errors.Is(err, fs.ErrNotExist) {
		return command.Output{}, fmt.Errorf("%s: %s is no longer there; nothing was changed: %w",
			UpdateName, found.path, errcode.New(errcode.ArtifactFileMissing, "name", filepath.Base(found.path)))
	}
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: cannot read the file: %w", UpdateName, err)
	}
	result, err := update.result(ctx, found, current, input)
	if err != nil {
		return command.Output{}, err
	}
	if reference, external := externalReference(found.kind, result); external {
		return command.Output{}, fmt.Errorf("%s: the page would load %s from the network, which the viewer forbids; inline it and call again; nothing was changed: %w",
			UpdateName, reference, errcode.New(errcode.ArtifactExternalReference, "reference", reference))
	}
	if err := checkPresentation(UpdateName, filepath.Base(found.path), found.kind, result, current); err != nil {
		return command.Output{}, err
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	if input.Beside {
		return update.writeBeside(ctx, found, result)
	}
	return update.rewrite(ctx, found, current, result)
}

// result is the new content of the artifact: the staged file of from, of
// the artifact's kind, or the page changed.
func (update *Update) result(ctx context.Context, found target, current []byte, input updateInput) ([]byte, error) {
	if input.From == "" {
		result, err := changed(string(current), input)
		return []byte(result), err
	}
	staged, err := files.StagedFile(ctx, update.deps.Staged, input.From)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", UpdateName, err)
	}
	if kind, ok := artifact.KindOf(staged.Name); !ok || kind != found.kind {
		return nil, fmt.Errorf("%s: %s is not a %s, the kind of %s; nothing was changed: %w",
			UpdateName, staged.Name, found.kind, filepath.Base(found.path), errcode.New(errcode.ArtifactUnsupportedKind, "name", staged.Name))
	}
	return staged.Data, nil
}

// rewrite overwrites the file of the artifact with data and has its record
// follow: the new hash, the update time, the contamination kept once set.
func (update *Update) rewrite(ctx context.Context, found target, previous, data []byte) (command.Output, error) {
	if err := files.WriteAtomic(found.path, data, filePerm); err != nil {
		return command.Output{}, fmt.Errorf("%s: cannot write the file: %w", UpdateName, err)
	}
	hash := artifact.Hash(data)
	card := Card{Path: found.path, Name: filepath.Base(found.path), Kind: found.kind, Size: int64(len(data)), Changed: true}
	if found.record != nil {
		invocation, _ := command.InvocationFrom(ctx)
		record := *found.record
		record.Hash, record.UpdatedAt = hash, update.deps.now()
		record.Contaminated = record.Contaminated || invocation.Contaminated
		if err := update.deps.Store.UpdateArtifact(ctx, record); err != nil {
			// The record must describe the file: put the previous content
			// back rather than leave a change Kleia cannot tell from the
			// user's.
			_ = files.WriteAtomic(found.path, previous, filePerm)
			return command.Output{}, fmt.Errorf("%s: the %s's record could not be updated; nothing was changed: %w", UpdateName, found.kind, err)
		}
		card.ID = record.ID
	}
	update.notify(found.path)
	journal := facts(card, hash)
	journal["previous_hash"] = artifact.Hash(previous)
	return update.output(card, journal, fmt.Sprintf("Changed the %s %s (%d bytes). The user's card shows the new version.", card.Kind, card.Path, card.Size))
}

// writeBeside writes the change as a new artifact next to the file, which
// stays as the user left it.
func (update *Update) writeBeside(ctx context.Context, found target, data []byte) (command.Output, error) {
	path := found.path
	card, hash, err := update.deps.writeArtifact(ctx, filepath.Dir(path), madeFile{name: filepath.Base(path), kind: found.kind, data: data})
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	journal := facts(card, hash)
	journal["beside"] = path
	return update.output(card, journal, fmt.Sprintf("The user chose to keep %s as they edited it: the change was written as a new %s, %s (%d bytes). The user sees it as a card in the conversation.",
		path, card.Kind, card.Path, card.Size))
}

func (update *Update) output(card Card, journal map[string]string, text string) (command.Output, error) {
	raw, err := json.Marshal(card)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	return command.Output{Text: text, Data: raw, Journal: journal}, nil
}

// notify tells Deps.Changed that the file of path was rewritten.
func (update *Update) notify(path string) {
	if update.deps.Changed != nil {
		update.deps.Changed(path)
	}
}

// resolve finds the artifact a reference names: the record of an id, or of
// an absolute path. In incognito no record is read: an absolute path to a
// page inside the allowed folders is changed as it is. The file's path is
// checked by the guard for writing.
func (update *Update) resolve(ctx context.Context, input updateInput) (target, error) {
	reference := strings.TrimSpace(input.Artifact)
	guard, err := update.deps.guard()
	if err != nil {
		return target{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	found := target{path: reference}
	if update.deps.recording() {
		record, err := update.record(ctx, guard, reference)
		if err != nil {
			return target{}, err
		}
		found = target{path: record.Path, record: &record}
	} else if !filepath.IsAbs(reference) {
		return target{}, notFound(reference)
	}
	kind, ok := artifact.KindOf(found.path)
	if found.record != nil {
		kind, ok = found.record.Kind, true
	}
	// A spreadsheet, document or presentation is only replaced whole, by a
	// file code.run produced.
	if !ok || kind != ports.ArtifactPage && input.From == "" {
		return target{}, fmt.Errorf("%s: %s is not a web page; this tool changes pages, and replaces other artifacts whole from a file code.run produced (from); nothing was changed: %w",
			UpdateName, found.path, errcode.New(errcode.ArtifactUnsupportedKind, "name", filepath.Base(found.path)))
	}
	found.kind = kind
	found.path, err = files.CheckAccess(guard, found.path, fsguard.Write)
	if err != nil {
		return target{}, fmt.Errorf("%s: %w", UpdateName, err)
	}
	return found, nil
}

// record is the record a reference names: by path when it is an absolute
// one (resolved as the guard resolves it, as the record keeps it), by id
// otherwise.
func (update *Update) record(ctx context.Context, guard *fsguard.Guard, reference string) (ports.Artifact, error) {
	var (
		record ports.Artifact
		err    error
	)
	if filepath.IsAbs(reference) {
		path := reference
		if resolved, resolveErr := guard.Resolve(reference); resolveErr == nil {
			path = resolved
		}
		record, err = update.deps.Store.ArtifactByPath(ctx, path)
	} else {
		record, err = update.deps.Store.Artifact(ctx, reference)
	}
	if errors.Is(err, ports.ErrArtifactNotFound) {
		return ports.Artifact{}, notFound(reference)
	}
	if err != nil {
		return ports.Artifact{}, fmt.Errorf("%s: the record: %w", UpdateName, err)
	}
	return record, nil
}

func notFound(reference string) error {
	return fmt.Errorf("%s: no artifact is %q; name a page by the id of its card or the absolute path of its file; nothing was changed: %w",
		UpdateName, reference, errcode.New(errcode.ArtifactNotFound))
}

// parseUpdate reads the arguments: exactly one of replace and content.
func parseUpdate(args json.RawMessage) (updateInput, error) {
	var input updateInput
	if err := json.Unmarshal(args, &input); err != nil {
		return updateInput{}, fmt.Errorf("%s: %w", UpdateName, command.ErrInvalidArgs)
	}
	given := 0
	for _, present := range []bool{input.Replace != nil, input.Content != nil, input.From != ""} {
		if present {
			given++
		}
	}
	if strings.TrimSpace(input.Artifact) == "" || given != 1 {
		return updateInput{}, fmt.Errorf("%s: name the artifact, and give one of replace, content and from: %w", UpdateName, command.ErrInvalidArgs)
	}
	return input, nil
}

// changed is the page the change makes of current: the passage replaced,
// or the whole new content.
func changed(current string, input updateInput) (string, error) {
	if input.Replace == nil {
		return *input.Content, nil
	}
	result, count := artifact.ReplacePassage(current, input.Replace.Old, input.Replace.New)
	switch count {
	case 1:
		return result, nil
	case 0:
		return "", fmt.Errorf("%s: the passage to replace is not in the page; copy it exactly from the page as it is now; nothing was changed: %w",
			UpdateName, errcode.New(errcode.ArtifactPassageNotFound))
	default:
		return "", fmt.Errorf("%s: the passage to replace is in the page %d times; add the text around it so it occurs once; nothing was changed: %w",
			UpdateName, count, errcode.New(errcode.ArtifactPassageAmbiguous, "count", strconv.Itoa(count)))
	}
}
