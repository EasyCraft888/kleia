package artifact_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/modules/artifact"
	"github.com/easycraft/kleia/internal/ports"
)

const budget = "<h1>Budget</h1><p>Rent</p><p>Food</p>"

func hashOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func marshal(t *testing.T, args map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// page creates budget.html and returns its card.
func (world *fixture) page(t *testing.T) artifact.Card {
	t.Helper()
	output, err := world.create(t, map[string]string{"name": "budget.html", "content": budget})
	if err != nil {
		t.Fatal(err)
	}
	return card(t, output)
}

func (world *fixture) change(t *testing.T, args map[string]any) (command.Output, error) {
	t.Helper()
	return world.update.Run(context.Background(), marshal(t, args))
}

func (world *fixture) saved(t *testing.T, id string) ports.Artifact {
	t.Helper()
	record, err := world.store.Artifact(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func reads(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Errorf("%s reads %q (%v), want %q", filepath.Base(path), data, err, want)
	}
}

func codeOf(err error) errcode.Code {
	if coded, ok := errcode.As(err); ok {
		return coded.Code
	}
	return ""
}

func TestUpdateReplacesAPassageAndTheRecordFollows(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	output, err := world.change(t, map[string]any{"artifact": created.ID, "replace": map[string]string{"old": "Rent", "new": "Rent and heating"}})
	if err != nil {
		t.Fatal(err)
	}
	want := "<h1>Budget</h1><p>Rent and heating</p><p>Food</p>"
	reads(t, created.Path, want)
	got := card(t, output)
	if !got.Changed || got.ID != created.ID || got.Path != created.Path || got.Size != int64(len(want)) {
		t.Errorf("card %+v", got)
	}
	if record := world.saved(t, created.ID); record.Hash != hashOf(want) || len(world.store.saved) != 1 {
		t.Errorf("record %+v, records %d", record, len(world.store.saved))
	}
	if output.Journal["path"] != created.Path || output.Journal["kind"] != "page" || output.Journal["hash"] != hashOf(want) ||
		output.Journal["previous_hash"] != hashOf(budget) || output.Journal["size"] != strconv.Itoa(len(want)) || len(output.Journal) != 5 {
		t.Errorf("journal %v", output.Journal)
	}
	if !slices.Equal(world.changed, []string{created.Path}) {
		t.Errorf("changed %v", world.changed)
	}
}

func TestUpdateRewritesAPageNamedByItsPath(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	if _, err := world.change(t, map[string]any{"artifact": created.Path, "content": "<h1>2027</h1>"}); err != nil {
		t.Fatal(err)
	}
	reads(t, created.Path, "<h1>2027</h1>")
	if record := world.saved(t, created.ID); record.Hash != hashOf("<h1>2027</h1>") {
		t.Errorf("record %+v", record)
	}
}

func TestUpdateRefusalsChangeNothing(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	spreadsheet := ports.Artifact{ID: "sheet", Path: filepath.Join(world.folder, "budget.xlsx"), Kind: ports.ArtifactSpreadsheet}
	if err := world.store.SaveArtifact(context.Background(), spreadsheet); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		args map[string]any
		code errcode.Code
	}{
		"unknown id":         {map[string]any{"artifact": "none", "content": "x"}, errcode.ArtifactNotFound},
		"unknown path":       {map[string]any{"artifact": filepath.Join(world.folder, "other.html"), "content": "x"}, errcode.ArtifactNotFound},
		"another kind":       {map[string]any{"artifact": "sheet", "content": "x"}, errcode.ArtifactUnsupportedKind},
		"missing passage":    {map[string]any{"artifact": created.ID, "replace": map[string]string{"old": "Salaries", "new": "x"}}, errcode.ArtifactPassageNotFound},
		"ambiguous passage":  {map[string]any{"artifact": created.ID, "replace": map[string]string{"old": "<p>", "new": "<li>"}}, errcode.ArtifactPassageAmbiguous},
		"external reference": {map[string]any{"artifact": created.ID, "content": `<script src="https://cdn.example/a.js"></script>`}, errcode.ArtifactExternalReference},
	} {
		if _, err := world.change(t, test.args); codeOf(err) != test.code {
			t.Errorf("%s: %v, want %s", name, err, test.code)
		}
	}
	_, err := world.change(t, map[string]any{"artifact": created.ID, "replace": map[string]string{"old": "<p>", "new": "<li>"}})
	if coded, ok := errcode.As(err); !ok || coded.Params["count"] != "2" {
		t.Errorf("ambiguous passage: %v", err)
	}
	for _, args := range []map[string]any{
		{"artifact": created.ID},
		{"artifact": created.ID, "content": "x", "replace": map[string]string{"old": "Rent", "new": "x"}},
		{"artifact": " ", "content": "x"},
	} {
		if _, err := world.change(t, args); !errors.Is(err, command.ErrInvalidArgs) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if _, err := world.update.Run(context.Background(), json.RawMessage(`[`)); !errors.Is(err, command.ErrInvalidArgs) {
		t.Errorf("broken arguments: %v", err)
	}
	reads(t, created.Path, budget)
	if err := os.Remove(created.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := world.change(t, map[string]any{"artifact": created.ID, "content": "x"}); codeOf(err) != errcode.ArtifactFileMissing {
		t.Errorf("missing file: %v", err)
	}
	if len(world.changed) != 0 {
		t.Errorf("changed %v", world.changed)
	}
}

func TestUpdateInIncognitoChangesAPathWithoutARecord(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	world.incognito.Set(true, ports.IncognitoSettings{})
	private := filepath.Join(world.allowed, "private.html")
	if err := os.WriteFile(private, []byte("<p>a</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := world.change(t, map[string]any{"artifact": private, "content": "<p>b</p>"})
	if err != nil {
		t.Fatal(err)
	}
	reads(t, private, "<p>b</p>")
	if got := card(t, output); got.ID != "" || !got.Changed || len(world.store.saved) != 1 {
		t.Errorf("card %+v, records %+v", got, world.store.saved)
	}
	// No record is read in incognito: an id names nothing, a page Kleia
	// recorded is changed as any page, and its record stays as it was.
	if _, err := world.change(t, map[string]any{"artifact": created.ID, "content": "x"}); codeOf(err) != errcode.ArtifactNotFound {
		t.Errorf("by id: %v", err)
	}
	if _, err := world.change(t, map[string]any{"artifact": created.Path, "content": "<p>c</p>"}); err != nil {
		t.Fatal(err)
	}
	if record := world.saved(t, created.ID); record.Hash != hashOf(budget) {
		t.Errorf("the record changed in incognito: %+v", record)
	}
	notes := filepath.Join(world.allowed, "notes.txt")
	if _, err := world.change(t, map[string]any{"artifact": notes, "content": "x"}); codeOf(err) != errcode.ArtifactUnsupportedKind {
		t.Errorf("another kind: %v", err)
	}
	if _, err := world.change(t, map[string]any{"artifact": filepath.Join(t.TempDir(), "outside.html"), "content": "x"}); err == nil {
		t.Error("changed a page outside the allowed folders")
	}
}

func TestARecordThatCannotBeUpdatedLeavesTheFileAsItWas(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	world.store.failing = true
	if _, err := world.change(t, map[string]any{"artifact": created.ID, "content": "<p>new</p>"}); err == nil {
		t.Fatal("changed without its record")
	}
	reads(t, created.Path, budget)
}

func TestUpdateTargetsTheFolderOfTheFile(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	targeter, ok := world.update.(command.Targeter)
	if !ok || !slices.Equal(targeter.TargetKinds(), []command.TargetKind{command.TargetFolders}) {
		t.Fatal("artifact.update is not bounded by folders")
	}
	targets, err := targeter.Targets(context.Background(), marshal(t, map[string]any{"artifact": created.ID, "content": "x"}))
	if err != nil || !slices.Equal(targets.Folders, []string{world.folder}) {
		t.Errorf("targets %+v, %v", targets, err)
	}
	if _, err := targeter.Targets(context.Background(), marshal(t, map[string]any{"artifact": "none", "content": "x"})); codeOf(err) != errcode.ArtifactNotFound {
		t.Errorf("unknown artifact: %v", err)
	}
	spec, effects := world.update.Spec(), world.update.Effects()
	if spec.Name != artifact.UpdateName || effects.Impact != command.SideEffect || effects.Output != command.Trusted {
		t.Errorf("spec %+v, effects %+v", spec, effects)
	}
}

// execute runs artifact.update through a core whose rules write it on its
// own, in conversation c1, contaminated or not.
func (world *fixture) execute(t *testing.T, contaminated bool, args map[string]any) (command.Result, *commandtest.Env) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, artifact.UpdateName, "auto")
	result, err := env.Wrap(t, world.update).Execute(context.Background(),
		command.Invocation{Conversation: "c1", Contaminated: contaminated}, marshal(t, args))
	if err != nil {
		t.Fatal(err)
	}
	return result, env
}

func TestTheContaminatedMarkStaysOnceSet(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	result, _ := world.execute(t, true, map[string]any{"artifact": created.ID, "content": "<p>a</p>"})
	if result.Status != command.StatusSuccess || !world.saved(t, created.ID).Contaminated {
		t.Fatalf("status %s (%s), record %+v", result.Status, result.Note, world.saved(t, created.ID))
	}
	result, _ = world.execute(t, false, map[string]any{"artifact": created.ID, "content": "<p>b</p>"})
	if result.Status != command.StatusSuccess || !world.saved(t, created.ID).Contaminated {
		t.Errorf("status %s, record %+v", result.Status, world.saved(t, created.ID))
	}
}

func TestAnEditedScriptedPageInAContaminatedConversationStatesEveryReason(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	if err := os.WriteFile(created.Path, []byte("<p>Rent 900</p><p>Food</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"artifact": created.ID, "replace": map[string]string{"old": "<p>Food</p>", "new": `<button onclick="add()">Add</button>`}}
	result, env := world.execute(t, true, args)
	requests := env.Approver.Requests()
	if result.Status != command.StatusSuccess || len(requests) != 1 {
		t.Fatalf("status %s (%s), requests %+v", result.Status, result.Note, requests)
	}
	want := []string{artifact.EscalationConversationContaminated, artifact.EscalationEditedOutside, artifact.EscalationPageHasScript}
	if reasons := slices.Sorted(slices.Values(requests[0].Escalations)); !slices.Equal(reasons, want) {
		t.Errorf("reasons %q, want %q", reasons, want)
	}
	if requests[0].Details[artifact.FileDetail] != "budget.html" || requests[0].Details[artifact.ScriptDetail] == "" {
		t.Errorf("details %v", requests[0].Details)
	}
}

func TestWrittenBesideAnEditedPageAsksNothingAndLeavesItAsItIs(t *testing.T) {
	world := newFixture(t)
	created := world.page(t)
	if err := os.WriteFile(created.Path, []byte("<p>mine</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, env := world.execute(t, false, map[string]any{"artifact": created.ID, "content": "<p>new</p>", "beside": true})
	if result.Status != command.StatusSuccess || len(env.Approver.Requests()) != 0 {
		t.Fatalf("status %s (%s), requests %+v", result.Status, result.Note, env.Approver.Requests())
	}
	reads(t, created.Path, "<p>mine</p>")
	beside := filepath.Join(world.folder, "budget (2).html")
	reads(t, beside, "<p>new</p>")
	got := card(t, result.Output)
	if got.Path != beside || got.Changed || got.ID == "" || got.ID == created.ID || len(world.store.saved) != 2 {
		t.Errorf("card %+v, records %+v", got, world.store.saved)
	}
	if result.Output.Journal["beside"] != created.Path || len(world.changed) != 0 {
		t.Errorf("journal %v, changed %v", result.Output.Journal, world.changed)
	}
}
