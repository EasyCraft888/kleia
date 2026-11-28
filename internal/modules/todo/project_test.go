package todo

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

func TestTasksOfProjects(t *testing.T) {
	s := NewStore(Deps{Path: filepath.Join(t.TempDir(), FileName)})
	reno, err := s.Add(Draft{Title: "Call the plumber", Project: "reno"})
	if err != nil {
		t.Fatal(err)
	}
	loose, err := s.Add(Draft{Title: "Water the plants"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.view()
	if err != nil || !strings.Contains(doc.render(), "- [ ] Call the plumber <!-- id=t1 project=reno -->") {
		t.Errorf("file = %s, %v", doc.render(), err)
	}
	only := ports.ProjectFilter{Project: "reno"}
	if list, _ := s.List(StatusAll, only); len(list) != 1 || list[0].ID != reno.ID || list[0].Project != "reno" {
		t.Errorf("list = %+v", list)
	}
	if _, err := s.SetDone(loose.ID, true, only); !errors.Is(err, ErrUnknown) {
		t.Errorf("complete: %v", err)
	}
	if _, err := s.Delete(loose.ID, only); !errors.Is(err, ErrUnknown) {
		t.Errorf("delete: %v", err)
	}
	moved, err := s.SetProject(loose.ID, "reno")
	if err != nil || moved.Project != "reno" {
		t.Errorf("move = %+v, %v", moved, err)
	}
	if _, err := s.SetProject("t9", ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("move an unknown task: %v", err)
	}
	if hidden(moved).Project != "" {
		t.Error("a tool shows the project")
	}
}
