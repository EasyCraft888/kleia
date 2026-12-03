package artifact_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/command/commandtest"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/ports"
)

// stage holds a file a code run of the conversation c1 produced.
func (world *fixture) stage(handle, name, content string) {
	world.staged.Put("c1", handle, ports.CodeFile{Name: name, Data: []byte(content)})
}

// call runs an artifact tool through a core that writes on its own, in the
// conversation c1, contaminated or not.
func (world *fixture) call(t *testing.T, handler command.Handler, contaminated bool, args map[string]any) (command.Result, *commandtest.Env) {
	t.Helper()
	env := commandtest.NewEnv(t, command.Deps{}, "artifact.*", "auto")
	result, err := env.Wrap(t, handler).Execute(context.Background(),
		command.Invocation{Conversation: "c1", Contaminated: contaminated}, marshal(t, args))
	if err != nil {
		t.Fatal(err)
	}
	return result, env
}

func failedWith(t *testing.T, result command.Result, code errcode.Code) {
	t.Helper()
	if result.Error == nil || result.Error.Code != code {
		t.Fatalf("status %s (%s), want %s", result.Status, result.Note, code)
	}
}

func TestCreateWritesAStagedSpreadsheetWithItsRecord(t *testing.T) {
	world := newFixture(t)
	world.stage("run:r1/summary.xlsx", "summary.xlsx", "PK summary")
	// Without an extension, the name takes the staged file's.
	result, _ := world.call(t, world.handler, true, map[string]any{"name": "summary", "from": "run:r1/summary.xlsx"})
	if result.Status != command.StatusSuccess {
		t.Fatalf("status %s (%s)", result.Status, result.Note)
	}
	path := filepath.Join(world.folder, "summary.xlsx")
	reads(t, path, "PK summary")
	got := card(t, result.Output)
	if got.Kind != ports.ArtifactSpreadsheet || got.Path != path || got.Size != 10 {
		t.Fatalf("card %+v", got)
	}
	record := world.saved(t, got.ID)
	if record.Kind != ports.ArtifactSpreadsheet || record.Conversation != "c1" || !record.Contaminated || record.Hash != hashOf("PK summary") {
		t.Fatalf("record %+v", record)
	}
}

func TestCreateFromAStagedFileRefusesWhatItCannotWrite(t *testing.T) {
	world := newFixture(t)
	world.stage("run:r1/summary.xlsx", "summary.xlsx", "PK summary")
	world.stage("run:r1/data.csv", "data.csv", "a,b")
	world.stage("run:r1/page.html", "page.html", `<script src="https://cdn.example/x.js"></script>`)
	cases := []struct {
		args map[string]any
		code errcode.Code
	}{
		{map[string]any{"name": "summary.docx", "from": "run:r1/summary.xlsx"}, errcode.ArtifactUnsupportedKind},
		{map[string]any{"name": "data.csv", "from": "run:r1/data.csv"}, errcode.ArtifactUnsupportedKind},
		{map[string]any{"name": "page.html", "from": "run:r1/page.html"}, errcode.ArtifactExternalReference},
		{map[string]any{"name": "summary.xlsx", "from": "run:r9/summary.xlsx"}, errcode.CodeStagedNotFound},
	}
	for _, test := range cases {
		result, _ := world.call(t, world.handler, false, test.args)
		failedWith(t, result, test.code)
	}
	for _, args := range []map[string]any{
		{"name": "summary.xlsx"},
		{"name": "summary.xlsx", "content": "x", "from": "run:r1/summary.xlsx"},
		{"name": "out/summary.xlsx", "from": "run:r1/summary.xlsx"},
	} {
		if result, _ := world.call(t, world.handler, false, args); result.Status == command.StatusSuccess {
			t.Fatalf("%v: written", args)
		}
	}
	if _, err := os.Stat(world.folder); err == nil {
		entries, _ := os.ReadDir(world.folder)
		if len(entries) > 0 {
			t.Fatalf("written %v", entries)
		}
	}
}

func TestAStagedScriptedPageFromAContaminatedConversationIsConfirmed(t *testing.T) {
	world := newFixture(t)
	world.stage("run:r1/chart.html", "chart.html", "<script>draw()</script>")
	result, env := world.call(t, world.handler, true, map[string]any{"name": "chart.html", "from": "run:r1/chart.html"})
	if result.Status != command.StatusSuccess || len(env.Approver.Requests()) != 1 {
		t.Fatalf("status %s, requests %+v", result.Status, env.Approver.Requests())
	}
}

func TestUpdateReplacesASpreadsheetWholeFromAStagedFile(t *testing.T) {
	world := newFixture(t)
	world.stage("run:r1/report.xlsx", "report.xlsx", "PK 1")
	created, _ := world.call(t, world.handler, false, map[string]any{"name": "report.xlsx", "from": "run:r1/report.xlsx"})
	report := card(t, created.Output)
	world.stage("run:r2/report.xlsx", "report.xlsx", "PK 2")
	result, env := world.call(t, world.update, true, map[string]any{"artifact": report.ID, "from": "run:r2/report.xlsx"})
	if result.Status != command.StatusSuccess {
		t.Fatalf("status %s (%s)", result.Status, result.Note)
	}
	// Not edited outside Kleia: only the contaminated conversation's rule
	// asks, never the overwrite guard.
	for _, request := range env.Approver.Requests() {
		if len(request.Escalations) > 0 {
			t.Fatalf("escalated %v", request.Escalations)
		}
	}
	reads(t, report.Path, "PK 2")
	record := world.saved(t, report.ID)
	if record.Hash != hashOf("PK 2") || !record.Contaminated {
		t.Fatalf("record %+v", record)
	}
	if got := card(t, result.Output); got.Kind != ports.ArtifactSpreadsheet || !got.Changed {
		t.Fatalf("card %+v", got)
	}
	// Edited outside Kleia, it is written beside on request.
	if err := os.WriteFile(report.Path, []byte("PK mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, _ = world.call(t, world.update, false, map[string]any{"artifact": report.ID, "from": "run:r2/report.xlsx", "beside": true})
	if result.Status != command.StatusSuccess {
		t.Fatalf("status %s (%s)", result.Status, result.Note)
	}
	reads(t, report.Path, "PK mine")
	reads(t, filepath.Join(world.folder, "report (2).xlsx"), "PK 2")
}

func TestUpdateFromAStagedFileKeepsTheKind(t *testing.T) {
	world := newFixture(t)
	world.stage("run:r1/report.xlsx", "report.xlsx", "PK 1")
	world.stage("run:r1/letter.docx", "letter.docx", "PK letter")
	world.stage("run:r1/page.html", "page.html", "<p>new</p>")
	created, _ := world.call(t, world.handler, false, map[string]any{"name": "report.xlsx", "from": "run:r1/report.xlsx"})
	report := card(t, created.Output)
	page := world.page(t)
	result, _ := world.call(t, world.update, false, map[string]any{"artifact": report.ID, "from": "run:r1/letter.docx"})
	failedWith(t, result, errcode.ArtifactUnsupportedKind)
	result, _ = world.call(t, world.update, false, map[string]any{"artifact": report.ID, "content": "<p>x</p>"})
	failedWith(t, result, errcode.ArtifactUnsupportedKind)
	result, _ = world.call(t, world.update, false, map[string]any{"artifact": report.ID, "from": "run:r9/report.xlsx"})
	failedWith(t, result, errcode.CodeStagedNotFound)
	reads(t, report.Path, "PK 1")
	// A page is replaced whole from a staged page.
	if result, _ := world.call(t, world.update, false, map[string]any{"artifact": page.ID, "from": "run:r1/page.html"}); result.Status != command.StatusSuccess {
		t.Fatalf("status %s (%s)", result.Status, result.Note)
	}
	reads(t, page.Path, "<p>new</p>")
	if result, _ := world.call(t, world.update, false, map[string]any{"artifact": page.ID, "content": "x", "from": "run:r1/page.html"}); result.Status == command.StatusSuccess {
		t.Fatal("content and from were both taken")
	}
}
