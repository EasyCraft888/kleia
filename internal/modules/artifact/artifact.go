// Package artifact is the module of the files the assistant makes for the
// user (ADR 0088): a file on the user's disk, in the artifacts folder or
// another allowed folder, plus a light record of where it came from. This
// version writes and changes web pages, and writes the spreadsheets,
// documents and presentations code.run produced (artifact.create,
// artifact.update).
package artifact

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/domain/artifact"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/files"
	"github.com/easycraft/kleia/internal/ports"
)

// CreateName is the tool that makes a new artifact.
const CreateName = "artifact.create"

// The reasons a page is confirmed one by one (ADR 0088), as codes the
// interface translates into Kleia's own statements, and the detail that
// names the script found.
const (
	EscalationPageHasScript            = "artifact.page_has_script"
	EscalationConversationContaminated = "artifact.conversation_contaminated"
	ScriptDetail                       = "script"
)

const (
	// folderPerm is the mode of the folders the tool creates, the artifacts
	// folder on first use included (as files.create's).
	folderPerm = 0o750
	// filePerm is the mode of a file the tool writes.
	filePerm = 0o600
	// maxAttempts bounds the names a new artifact tries: "report (999).html"
	// is the last.
	maxAttempts = 999
)

// Defaults are the module's permission levels when no rule of the user
// matches: a new artifact never replaces a file, and a change only rewrites
// a file Kleia wrote (one the user edited asks first), so both are written
// on their own, as files.create (ADR 0088). A page's request runs on its
// own too: the user's consent is the viewer's host approval.
func Defaults() []ports.PermissionRule {
	return []ports.PermissionRule{
		{Pattern: CreateName, Level: ports.LevelAuto},
		{Pattern: UpdateName, Level: ports.LevelAuto},
		{Pattern: FetchName, Level: ports.LevelAuto},
	}
}

// Deps are the module's dependencies.
type Deps struct {
	// Settings returns the current settings: the artifacts folder and the
	// allowed folders are read on each call.
	Settings func() ports.Settings
	// Protected are the zones of the application, never accessible
	// (appdirs.Dirs.Protected).
	Protected []string
	// Store keeps the records.
	Store ports.ArtifactStore
	// Incognito: while it is on, the file is written and no record kept
	// (ADR 0036).
	Incognito ports.Incognito
	// Now is the clock of the records; nil: time.Now.
	Now func() time.Time
	// Changed is told the path of an artifact's file each time a change
	// rewrites it, for an open card or viewer to follow; nil: nobody is.
	Changed func(path string)
	// Staged are the files code runs produced: artifact.create and
	// artifact.update write one given by its handle (from). Nil: no handle
	// is known.
	Staged ports.StagedFiles
}

// Handlers returns the module's tools.
func Handlers(deps Deps) []command.Handler {
	return []command.Handler{&Create{deps: deps}, &Update{deps: deps}}
}

func (deps Deps) settings() ports.Settings {
	if deps.Settings == nil {
		return ports.Settings{}
	}
	return deps.Settings()
}

// guard is the files tools' guard: the allowed folders and the artifacts
// folder, never a protected zone.
func (deps Deps) guard() (*fsguard.Guard, error) {
	guard, err := files.Deps{Settings: deps.Settings, Protected: deps.Protected}.Guard()
	if err != nil {
		return nil, fmt.Errorf("artifact: %w", err)
	}
	return guard, nil
}

func (deps Deps) now() time.Time {
	if deps.Now == nil {
		return time.Now()
	}
	return deps.Now()
}

// recording tells whether records are kept: never in incognito.
func (deps Deps) recording() bool {
	return deps.Store != nil && (deps.Incognito == nil || !deps.Incognito.State().Active)
}

const createSchema = `{
  "type": "object",
  "required": ["name"],
  "properties": {
    "name": {"type": "string", "minLength": 1, "description": "File name, e.g. \"budget.html\" or \"summary.xlsx\"; without an extension, .html for content, the extension of the file for from. A name, not a path."},
    "content": {"type": "string", "description": "The whole page: one self-contained HTML document, its CSS and JavaScript inline. Give either content or from."},
    "from": {"type": "string", "minLength": 1, "description": "The handle of a file code.run produced, \"run:<run id>/<name>\": a .xlsx, .docx, .pptx or .html file, written as it is. The name must have the same extension. Give either content or from."},
    "folder": {"type": "string", "description": "An allowed folder to write the page to, only when the user asked for another place. Default: the artifacts folder."}
  },
  "additionalProperties": false
}`

// Create is the artifact.create tool.
type Create struct {
	deps Deps
}

var (
	_ command.Targeter  = (*Create)(nil)
	_ command.Escalator = (*Create)(nil)
)

// createSpreadsheetGuide teaches the spreadsheet flow (F7-7, ADR 0088 "The
// Office kinds").
const createSpreadsheetGuide = "A spreadsheet: build it in code.run with openpyxl " +
	"(several sheets, numbers and dates as typed cells, formulas as formulas, number formats, " +
	"column widths set to fit their content, since a date or number wider than its column shows as ### in Excel and LibreOffice), " +
	"save it to /out and name it in outputs, then give its handle as from. " +
	"Kleia shows no preview of it: the user opens it in their spreadsheet application, which computes the formulas on open. "

// Spec implements command.Handler.
func (create *Create) Spec() command.Spec {
	return command.Spec{
		Name: CreateName,
		Description: "Make a web page for the user: a new .html file the user can view in Kleia, open and keep. " +
			"Also writes a spreadsheet (.xlsx), document (.docx) or presentation (.pptx) code.run produced: give its handle as from, " +
			"and a name with the same extension; the user opens it from its card. " +
			createSpreadsheetGuide +
			createDocumentGuide +
			createPresentationGuide +
			"Write one self-contained HTML document: CSS in <style>, JavaScript in <script>, images as data: URLs. " +
			"The page has no network in Kleia's viewer: a script, style sheet, font, image or frame loaded from " +
			"http, https or // is refused, and nothing is written; inline it instead. Links the user clicks are fine. " +
			"For live data, the page asks Kleia, which asks the user once per site: GET only, over http or https, no header nor body. " +
			"Write this helper in the page: " +
			"function kleiaFetch(url) { return new Promise(function (resolve) { " +
			"var id = String(Math.random()); " +
			"window.addEventListener('message', function listen(event) { " +
			"if (event.data && event.data.kleia === 'fetch-result' && event.data.id === id) { " +
			"window.removeEventListener('message', listen); resolve(event.data); } }); " +
			"window.parent.postMessage({ kleia: 'fetch', id: id, url: url }, '*'); }); } " +
			"It resolves {ok: true, status, contentType, body} (body is text; base64 with encoding: 'base64' when the response is not text) " +
			"or {ok: false, error} (e.g. 'artifact.fetch_refused'); show the error in the page. " +
			"It works only inside Kleia's viewer: opened elsewhere, the page gets no answer. " +
			"The page lands in the artifacts folder unless the user asked for another allowed folder. " +
			"An existing file is never replaced: a taken name gets a suffix, e.g. \"report (2).html\". " +
			"The user sees a card with the page; tell them briefly what it does.",
		InputSchema: json.RawMessage(createSchema),
		Activity:    &command.Activity{Object: "name"},
	}
}

// Effects implements command.Handler.
func (create *Create) Effects() command.Effects {
	return command.Effects{Impact: command.SideEffect, Output: command.Trusted}
}

// TargetKinds implements command.Targeter: bounded by folders (ADR 0079).
func (create *Create) TargetKinds() []command.TargetKind {
	return []command.TargetKind{command.TargetFolders}
}

// Targets implements command.Targeter: the folder written, resolved as Run
// resolves it.
func (create *Create) Targets(_ context.Context, args json.RawMessage) (ports.Targets, error) {
	var input createInput
	if err := json.Unmarshal(args, &input); err != nil {
		return ports.Targets{}, fmt.Errorf("%s: %w", CreateName, command.ErrInvalidArgs)
	}
	folder := create.folder(input)
	guard, err := create.deps.guard()
	if err != nil {
		return ports.Targets{Folders: []string{folder}}, nil //nolint:nilerr // Run fails on the same guard; the folder is told as written
	}
	if resolved, err := guard.Resolve(folder); err == nil {
		folder = resolved
	}
	return ports.Targets{Folders: []string{folder}}, nil
}

// Escalate implements command.Escalator: a page that holds script, written
// from a contaminated conversation, is confirmed one by one, naming the
// script found (ADR 0088). Any other page follows the ordinary policy. In a
// contaminated conversation, the State of a page is the fingerprint of the
// content it would write, so a from file that changes while the
// confirmation waits is not written (F7-11).
func (create *Create) Escalate(ctx context.Context, args json.RawMessage) (command.Escalation, error) {
	invocation, _ := command.InvocationFrom(ctx)
	if !invocation.Contaminated {
		return command.Escalation{}, nil
	}
	var input createInput
	if err := json.Unmarshal(args, &input); err != nil {
		return command.Escalation{}, fmt.Errorf("%s: %w", CreateName, command.ErrInvalidArgs)
	}
	made, err := create.made(ctx, input)
	if err != nil || made.kind != ports.ArtifactPage {
		return command.Escalation{}, nil //nolint:nilerr // Run fails on the same arguments, with its code
	}
	state := artifact.Hash(made.data)
	found := artifact.Scripts(string(made.data))
	if len(found) == 0 {
		return command.Escalation{State: state}, nil
	}
	return command.Escalation{
		Reasons: []string{EscalationPageHasScript, EscalationConversationContaminated},
		Details: map[string]string{ScriptDetail: strings.Join(found, ", ")},
		State:   state,
	}, nil
}

type createInput struct {
	Name    string  `json:"name"`
	Content *string `json:"content"`
	From    string  `json:"from"`
	Folder  string  `json:"folder"`
}

// madeFile is the file a call makes: its name, kind and content.
type madeFile struct {
	name string
	kind ports.ArtifactKind
	data []byte
}

// made is the file the arguments make: a page from content, or the file
// code.run staged under from, of the kind of its name.
func (create *Create) made(ctx context.Context, input createInput) (madeFile, error) {
	if (input.Content == nil) == (input.From == "") {
		return madeFile{}, fmt.Errorf("%s: give either content or from: %w", CreateName, command.ErrInvalidArgs)
	}
	if input.Content != nil {
		name, err := pageName(input.Name)
		if err != nil {
			return madeFile{}, err
		}
		return madeFile{name: name, kind: ports.ArtifactPage, data: []byte(*input.Content)}, nil
	}
	staged, err := files.StagedFile(ctx, create.deps.Staged, input.From)
	if err != nil {
		return madeFile{}, fmt.Errorf("%s: %w", CreateName, err)
	}
	name, kind, err := stagedName(input.Name, staged.Name)
	if err != nil {
		return madeFile{}, err
	}
	return madeFile{name: name, kind: kind, data: staged.Data}, nil
}

// Card is the structured result of artifact.create and artifact.update
// (Output.Data): the card of the thread.
type Card struct {
	// ID is the record's id; empty in incognito, where no record is kept.
	ID   string             `json:"id"`
	Path string             `json:"path"`
	Name string             `json:"name"`
	Kind ports.ArtifactKind `json:"kind"`
	Size int64              `json:"size"`
	// Changed: the call changed this existing artifact in place, which the
	// thread shows as a line, not as a second card.
	Changed bool `json:"changed,omitempty"`
}

// folder is where the page goes: the folder asked for, or the artifacts
// folder.
func (create *Create) folder(input createInput) string {
	if folder := strings.TrimSpace(input.Folder); folder != "" {
		return folder
	}
	return create.deps.settings().ArtifactsFolder
}

// Run implements command.Handler.
func (create *Create) Run(ctx context.Context, args json.RawMessage) (command.Output, error) {
	var input createInput
	if err := json.Unmarshal(args, &input); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CreateName, command.ErrInvalidArgs)
	}
	made, err := create.made(ctx, input)
	if err != nil {
		return command.Output{}, err
	}
	if reference, found := externalReference(made.kind, made.data); found {
		return command.Output{}, fmt.Errorf("%s: the page loads %s from the network, which the viewer forbids; inline it (a data: URL, CSS in <style>, JavaScript in <script>) and call again; nothing was written: %w",
			CreateName, reference, errcode.New(errcode.ArtifactExternalReference, "reference", reference))
	}
	if err := checkPresentation(CreateName, made.name, made.kind, made.data, nil); err != nil {
		return command.Output{}, err
	}
	folder := create.folder(input)
	if folder == "" {
		return command.Output{}, fmt.Errorf("%s: no artifacts folder is set; the user can choose one in the settings", CreateName)
	}
	guard, err := create.deps.guard()
	if err != nil {
		return command.Output{}, err
	}
	folder, err = files.CheckAccess(guard, folder, fsguard.Write)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CreateName, err)
	}
	if err := ctx.Err(); err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CreateName, err)
	}
	card, hash, err := create.deps.writeArtifact(ctx, folder, made)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CreateName, err)
	}
	raw, err := json.Marshal(card)
	if err != nil {
		return command.Output{}, fmt.Errorf("%s: %w", CreateName, err)
	}
	return command.Output{
		Text:    fmt.Sprintf("Created the %s %s (%d bytes). The user sees it as a card in the conversation, %s.", card.Kind, card.Path, card.Size, cardUse(card.Kind)),
		Data:    raw,
		Journal: facts(card, hash),
	}, nil
}

// writeArtifact writes a new artifact to the first free name of folder,
// and keeps its record outside incognito. It returns the artifact's card
// and the hash of its content.
func (deps Deps) writeArtifact(ctx context.Context, folder string, made madeFile) (Card, string, error) {
	path, err := writeNew(folder, made.name, made.data)
	if err != nil {
		return Card{}, "", err
	}
	hash := artifact.Hash(made.data)
	card := Card{Path: path, Name: filepath.Base(path), Kind: made.kind, Size: int64(len(made.data))}
	if deps.recording() {
		card.ID, err = deps.record(ctx, path, made.kind, hash)
		if err != nil {
			// A file Kleia wrote outside incognito always has its record:
			// without one, its origin would be lost (ADR 0088).
			_ = os.Remove(path)
			return Card{}, "", fmt.Errorf("the %s's record could not be kept; nothing was written: %w", made.kind, err)
		}
	}
	return card, hash, nil
}

// record keeps the record of an artifact written in the running call's
// conversation, with its contamination.
func (deps Deps) record(ctx context.Context, path string, kind ports.ArtifactKind, hash string) (string, error) {
	invocation, _ := command.InvocationFrom(ctx)
	now := deps.now()
	record := ports.Artifact{
		ID: newID(), Path: path, Kind: kind, Conversation: invocation.Conversation,
		Hash: hash, Contaminated: invocation.Contaminated, CreatedAt: now, UpdatedAt: now,
	}
	if err := deps.Store.SaveArtifact(ctx, record); err != nil {
		return "", fmt.Errorf("record: %w", err)
	}
	return record.ID, nil
}

// facts are the journal's facts of a page written: never its content.
func facts(card Card, hash string) map[string]string {
	return map[string]string{
		"path": card.Path, "kind": string(card.Kind), "size": strconv.FormatInt(card.Size, 10), "hash": hash,
	}
}

// pageName checks the name of a page: a file name, .html added when it has
// no extension, of a kind this tool writes.
func pageName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if err := fileName(name); err != nil {
		return "", err
	}
	if filepath.Ext(name) == "" {
		name += artifact.PageExtension
	}
	if kind, ok := artifact.KindOf(name); !ok || kind != ports.ArtifactPage {
		return "", fmt.Errorf("%s: %s is not a web page; this tool writes .html files only; nothing was written: %w",
			CreateName, name, errcode.New(errcode.ArtifactUnsupportedKind, "name", name))
	}
	return name, nil
}

// stagedName checks the name of an artifact written from a staged file: a
// file name, the staged file's extension added when it has none, of the
// same kind as the staged file.
func stagedName(raw, staged string) (string, ports.ArtifactKind, error) {
	name := strings.TrimSpace(raw)
	if err := fileName(name); err != nil {
		return "", "", err
	}
	if filepath.Ext(name) == "" {
		name += filepath.Ext(staged)
	}
	kind, ok := artifact.KindOf(name)
	stagedKind, stagedOK := artifact.KindOf(staged)
	if !ok || !stagedOK || kind != stagedKind {
		return "", "", fmt.Errorf("%s: %s cannot be written as %s: an artifact is a .html, .xlsx, .docx or .pptx file of the kind of the file code.run produced; nothing was written: %w",
			CreateName, staged, name, errcode.New(errcode.ArtifactUnsupportedKind, "name", name))
	}
	return name, kind, nil
}

// fileName refuses a name that is a path.
func fileName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return fmt.Errorf("%s: the name is a file name such as \"report.html\", not a path; use folder for another place: %w",
			CreateName, command.ErrInvalidArgs)
	}
	return nil
}

// externalReference is the first network resource a page loads; only a
// page is checked.
func externalReference(kind ports.ArtifactKind, data []byte) (string, bool) {
	if kind != ports.ArtifactPage {
		return "", false
	}
	return artifact.ExternalReference(string(data))
}

// cardUse is what the user does with the card of a kind, for the model.
func cardUse(kind ports.ArtifactKind) string {
	if kind == ports.ArtifactPage {
		return "with a viewer"
	}
	return "to open it or show it in its folder"
}

// writeNew writes data to the first free name of folder (artifact.Candidate)
// and returns its path. The name is taken by an exclusive creation, so two
// calls never take the same one; the content then replaces the empty file
// through a temporary file renamed into place.
func writeNew(folder, name string, data []byte) (string, error) {
	if err := os.MkdirAll(folder, folderPerm); err != nil {
		return "", fmt.Errorf("cannot create the folder: %w", err)
	}
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		path := filepath.Join(folder, artifact.Candidate(name, attempt))
		claimed, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm) // #nosec G304 -- the folder passed fsguard; the name is a file name
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("cannot create the file: %w", err)
		}
		_ = claimed.Close()
		if err := files.WriteAtomic(path, data, filePerm); err != nil {
			_ = os.Remove(path)
			return "", fmt.Errorf("cannot write the file: %w", err)
		}
		return path, nil
	}
	return "", fmt.Errorf("every name from %s to %s is taken; choose another name", name, artifact.Candidate(name, maxAttempts))
}

func newID() string {
	var buffer [12]byte
	_, _ = rand.Read(buffer[:])
	return hex.EncodeToString(buffer[:])
}
