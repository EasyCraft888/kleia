package acceptance_test

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/skillfs"
	"github.com/easycraft/kleia/internal/adapters/wails"
)

var importClock = time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

// repeatMarker writes {N x} as N times "x" in a table cell.
var repeatMarker = regexp.MustCompile(`\{(\d+) x\}`)

func cellContent(v string) string {
	v = strings.ReplaceAll(strings.TrimSpace(v), `\n`, "\n")
	return repeatMarker.ReplaceAllStringFunc(v, func(m string) string {
		n, _ := strconv.Atoi(repeatMarker.FindStringSubmatch(m)[1])
		return strings.Repeat("x", n)
	}) + "\n"
}

// importWorld is the import side of the skill scenarios.
type importWorld struct {
	picked string // "" : the user cancels
	review wails.SkillImport
}

func (w *skillsWorld) service() *wails.SkillsService {
	if w.skillsService == nil {
		w.skillsService = wails.NewSkillsService(w.store, wails.SkillsDeps{
			Pick: func() (string, error) { return w.imports.picked, nil },
			Read: skillfs.ReadSource, Name: skillfs.SourceName,
			Now: func() time.Time { return importClock },
		})
	}
	return w.skillsService
}

func initSkillsImport(sc *godog.ScenarioContext, world func() *skillsWorld) {
	sc.Step(`^the user picks the archive "([^"]+)" holding:$`, func(name string, table *godog.Table) error {
		w := world()
		p := filepath.Join(w.root, name)
		f, err := os.Create(p)
		if err != nil {
			return err
		}
		zw := zip.NewWriter(f)
		for _, row := range table.Rows[1:] {
			e, err := zw.Create(strings.TrimSpace(row.Cells[0].Value))
			if err != nil {
				return err
			}
			if _, err := e.Write([]byte(cellContent(row.Cells[1].Value))); err != nil {
				return err
			}
		}
		if err := zw.Close(); err != nil {
			return err
		}
		w.imports.picked = p
		return f.Close()
	})
	sc.Step(`^the user picks the folder "([^"]+)" holding:$`, func(name string, table *godog.Table) error {
		w := world()
		dir := filepath.Join(w.root, name)
		for _, row := range table.Rows[1:] {
			p := filepath.Join(dir, filepath.FromSlash(strings.TrimSpace(row.Cells[0].Value)))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(p, []byte(cellContent(row.Cells[1].Value)), 0o600); err != nil {
				return err
			}
		}
		w.imports.picked = dir
		return nil
	})
	sc.Step(`^the user cancels the picker$`, func() { world().imports.picked = "" })
	sc.Step(`^the user reviews the skill to import$`, func() {
		w := world()
		w.imports.review, w.err = w.service().Review(context.Background())
	})
	sc.Step(`^the review shows the skill "([^"]+)" described "([^"]*)" with the files "([^"]*)"$`, func(name, desc, files string) error {
		w := world()
		if w.err != nil {
			return w.err
		}
		r := w.imports.review
		if r.Name != name || r.Description != desc || strings.Join(r.Files, ", ") != files {
			return fmt.Errorf("review %+v", r)
		}
		return nil
	})
	sc.Step(`^the review shows the instructions "([^"]*)"$`, func(text string) error {
		if got := strings.TrimSpace(world().imports.review.Instructions); got != text {
			return fmt.Errorf("instructions %q", got)
		}
		return nil
	})
	sc.Step(`^the user confirms the import$`, func() error {
		w := world()
		if w.err != nil {
			return w.err
		}
		_, err := w.service().Import(context.Background(), w.imports.review.Token)
		return err
	})
	sc.Step(`^the skill "([^"]+)" was imported on "([^"]+)"$`, func(name, at string) error {
		s, err := world().store.Get(context.Background(), name)
		if err != nil {
			return err
		}
		if got := s.ImportedAt.UTC().Format(time.RFC3339); got != at {
			return fmt.Errorf("imported at %s", got)
		}
		return nil
	})
	sc.Step(`^the import is refused with "([^"]*)" and the parameters "([^"]*)"$`, func(code, params string) error {
		return codeIs(world().err, code, params)
	})
	sc.Step(`^there is nothing to review$`, func() error {
		w := world()
		if w.err != nil || w.imports.review.Token != "" {
			return errors.Join(w.err, fmt.Errorf("review %+v", w.imports.review))
		}
		return nil
	})
}
