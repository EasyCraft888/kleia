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
	"github.com/easycraft/kleia/internal/modules/providers/openai"
	"github.com/easycraft/kleia/internal/modules/skills"
	"github.com/easycraft/kleia/internal/ports"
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
	step(sc, `^the user picks the archive "([^"]+)" holding:$`, func(name string, table *godog.Table) error {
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
	step(sc, `^the user picks the folder "([^"]+)" holding:$`, func(name string, table *godog.Table) error {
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
	step(sc, `^the user cancels the picker$`, func() { world().imports.picked = "" })
	step(sc, `^the user reviews the skill to import$`, func() {
		w := world()
		w.imports.review, w.err = w.service().Review(context.Background())
	})
	step(sc, `^the review shows the skill "([^"]+)" described "([^"]*)" with the files "([^"]*)"$`, func(name, desc, files string) error {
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
	step(sc, `^the review shows the instructions "([^"]*)"$`, func(text string) error {
		if got := strings.TrimSpace(world().imports.review.Instructions); got != text {
			return fmt.Errorf("instructions %q", got)
		}
		return nil
	})
	step(sc, `^the user confirms the import$`, func() error {
		w := world()
		if w.err != nil {
			return w.err
		}
		_, err := w.service().Import(context.Background(), w.imports.review.Token)
		return err
	})
	step(sc, `^the skill "([^"]+)" was imported on "([^"]+)"$`, func(name, at string) error {
		s, err := world().store.Get(context.Background(), name)
		if err != nil {
			return err
		}
		if got := s.ImportedAt.UTC().Format(time.RFC3339); got != at {
			return fmt.Errorf("imported at %s", got)
		}
		return nil
	})
	step(sc, `^the import is refused with "([^"]*)" and the parameters "([^"]*)"$`, func(code, params string) error {
		return codeIs(world().err, code, params)
	})
	step(sc, `^there is nothing to review$`, func() error {
		w := world()
		if w.err != nil || w.imports.review.Token != "" {
			return errors.Join(w.err, fmt.Errorf("review %+v", w.imports.review))
		}
		return nil
	})
}

func initSkillsInvoke(sc *godog.ScenarioContext, world func() *skillsWorld) {
	step(sc, `^the user asks "([^"]*)" with the skill "([^"]+)"$`, func(text, name string) error {
		w := world()
		if err := w.start(); err != nil {
			return err
		}
		done, err := w.agent.manager.StartWithSkill(context.Background(), skillsConversation, text, name)
		if err != nil {
			return err
		}
		select {
		case w.agent.outcome = <-done:
			return nil
		case <-time.After(settleLimit):
			return errors.New("the request did not end")
		}
	})
	step(sc, `^the first model request already holds the instructions "([^"]*)"$`, func(text string) error {
		reqs := world().agent.fake.Requests()
		if len(reqs) == 0 {
			return errors.New("no model request")
		}
		for _, m := range reqs[0].Messages {
			for _, p := range m.Parts {
				if r, ok := p.(ports.ToolResultPart); ok && strings.Contains(r.Content, text) {
					return nil
				}
			}
		}
		return fmt.Errorf("the first request does not hold %q: %+v", text, reqs[0].Messages)
	})
	step(sc, `^the model was called once$`, func() error {
		if n := len(world().agent.fake.Requests()); n != 1 {
			return fmt.Errorf("%d model calls", n)
		}
		return nil
	})
	step(sc, `^the journal records the call of "([^"]+)" by the user, decided "([^"]+)"$`, func(tool, decision string) error {
		for _, e := range world().agent.journal.Entries() {
			if e.Tool == tool && string(e.Decision) == decision && len(e.Chain) == 1 && e.Chain[0].Kind == ports.CallerUser {
				return nil
			}
		}
		return fmt.Errorf("no entry by the user: %+v", world().agent.journal.Entries())
	})
	step(sc, `^the thread shows that the skill "([^"]+)" was used$`, func(name string) error {
		conv, err := world().agent.store.Load(context.Background(), skillsConversation)
		if err != nil {
			return err
		}
		for _, m := range wails.Transcript(conv.Messages, nil) {
			for _, c := range m.ToolCalls {
				if c.Name == skills.Name && strings.Contains(string(c.Args), `"`+name+`"`) && c.Status == "success" {
					return nil
				}
			}
		}
		return fmt.Errorf("no %s call in the thread", skills.Name)
	})
	step(sc, `^the provider "(Anthropic|OpenRouter|LM Studio)" replays an answer$`, func(name string) error {
		adapter, answer := adapterOpenAI, "lmstudio_text.sse"
		if name == adapterAnthropic {
			adapter, answer = adapterAnthropic, "text.sse"
		}
		if err := providers.use(adapter); err != nil {
			return err
		}
		if name == "OpenRouter" {
			providers.baseURL, providers.withKey = openai.OpenRouterURL, true
		}
		r, err := providers.recorded(answer)
		if err != nil {
			return err
		}
		providers.transport.responses = append(providers.transport.responses, r)
		if err := providers.build(); err != nil {
			return err
		}
		world().agent.llm = providers.llm
		return nil
	})
	step(sc, `^the first provider request returns "([^"]*)" for the call "([^"]+)"$`, func(text, id string) error {
		reqs := providers.transport.received()
		if len(reqs) == 0 {
			return fmt.Errorf("no provider request (outcome: %w)", world().agent.outcome)
		}
		got, ok := reqs[0].toolResult(id)
		if !ok || !strings.Contains(got, text) {
			return fmt.Errorf("result of %s: %q", id, got)
		}
		return nil
	})
}
