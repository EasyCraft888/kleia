package wails_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/todo"
)

func sentCode(t *testing.T, err error) string {
	t.Helper()
	var sent wails.ErrorPayload
	if jsonErr := json.Unmarshal(wails.MarshalError(err), &sent); jsonErr != nil {
		t.Fatal(jsonErr)
	}
	return string(sent.Code)
}

func TestTasksServiceRoundTrip(t *testing.T) {
	changes := 0
	service := wails.NewTasksService(todo.NewStore(todo.Deps{
		Path:    filepath.Join(t.TempDir(), todo.FileName),
		Changed: func() { changes++ },
	}))
	added, err := service.Add(todo.Draft{Title: "Call", Due: "2026-11-30"})
	if err != nil || added != (todo.Task{ID: "t1", Title: "Call", Due: "2026-11-30", Priority: todo.PriorityNormal}) {
		t.Fatalf("Add = %+v, %v", added, err)
	}
	high := todo.PriorityHigh
	if got, err := service.Update("t1", todo.Patch{Priority: &high}); err != nil || got.Priority != high {
		t.Fatalf("Update = %+v, %v", got, err)
	}
	if got, err := service.SetDone("t1", true); err != nil || !got.Done {
		t.Fatalf("SetDone = %+v, %v", got, err)
	}
	if got, err := service.List("done"); err != nil || len(got) != 1 {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if err := service.Delete("t1"); err != nil {
		t.Fatal(err)
	}
	if got, err := service.List(""); err != nil || len(got) != 0 {
		t.Fatalf("List = %+v, %v", got, err)
	}
	if changes != 4 {
		t.Fatalf("%d changes, want 4", changes)
	}
}

func TestTasksServiceRefusals(t *testing.T) {
	service := wails.NewTasksService(todo.NewStore(todo.Deps{Path: filepath.Join(t.TempDir(), todo.FileName)}))
	if _, err := service.List("later"); sentCode(t, err) != "tasks.invalid" {
		t.Fatalf("List: %v", err)
	}
	if _, err := service.Update("t1", todo.Patch{}); sentCode(t, err) != "tasks.invalid" {
		t.Fatalf("Update: %v", err)
	}
	title := "x"
	if _, err := service.Update("t1", todo.Patch{Title: &title}); sentCode(t, err) != "tasks.not_found" {
		t.Fatalf("Update: %v", err)
	}
}

// An unreadable task file stays internal: its text never reaches the
// interface.
func TestTasksServiceUnexpectedError(t *testing.T) {
	path := filepath.Join(t.TempDir(), todo.FileName)
	if err := os.MkdirAll(path, 0o700); err != nil { // a folder where the file should be
		t.Fatal(err)
	}
	service := wails.NewTasksService(todo.NewStore(todo.Deps{Path: path}))
	if _, err := service.List("all"); sentCode(t, err) != "internal" {
		t.Fatalf("List: %v", err)
	}
	if _, err := service.Add(todo.Draft{Title: "x"}); sentCode(t, err) != "internal" {
		t.Fatalf("Add: %v", err)
	}
}
