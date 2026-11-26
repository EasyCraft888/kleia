package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/command"
	"github.com/easycraft/kleia/internal/modules/knowledge"
	"github.com/easycraft/kleia/internal/ports"
	"github.com/easycraft/kleia/internal/ports/embeddertest"
)

// Scoped search steps (E23-4, ADR 0064): knowledge.search searches only
// the active scope the core resolves; its arguments only narrow it. They
// run on the knowledge.search world of E16-7.

func initScopedSearch(sc *godog.ScenarioContext) {
	world := func() (*knowledgeSearchWorld, error) {
		if ksw == nil {
			return nil, errors.New("no index: the Background fills it")
		}
		return ksw, nil
	}
	step(sc, `^the indexed email "([^"]+)" of the account "([^"]+)", dated "([^"]+)", holds the passage "([^"]+)"$`,
		func(ctx context.Context, id, account, date, text string) error {
			w, err := world()
			if err != nil {
				return err
			}
			at, err := time.Parse(time.DateOnly, date)
			if err != nil {
				return fmt.Errorf("date: %w", err)
			}
			return w.index.Upsert(ctx, ports.KnowledgeSource{KnowledgeRef: ports.KnowledgeRef{Kind: ports.KnowledgeEmail, Ref: id}},
				[]ports.KnowledgeChunk{{Text: text, Vector: embeddertest.Vector(text, 64), Meta: ports.KnowledgeMeta{Account: account, Date: at}}})
		})
	step(sc, `^the active scope holds the folder "([^"]+)" and the emails of the account "([^"]+)"$`, func(folder, account string) error {
		w, err := world()
		if err != nil {
			return err
		}
		w.scope = &ports.KnowledgeScope{ID: "default", Name: "Default", Sources: []ports.KnowledgeScopeSource{
			{Kind: ports.KnowledgeFile, Ref: folder}, {Kind: ports.KnowledgeEmail, Ref: account},
		}}
		return nil
	})
	step(sc, `^the active scope holds nothing$`, func() error {
		w, err := world()
		if err != nil {
			return err
		}
		w.scope = &ports.KnowledgeScope{ID: "default", Name: "Default"}
		return nil
	})
	step(sc, `^the knowledge search finds passages from:$`, func(table *godog.Table) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil || w.result.Status != command.StatusSuccess {
			return fmt.Errorf("status %s (%s), error %w", w.result.Status, w.result.Note, w.err)
		}
		var data knowledge.Results
		if err := json.Unmarshal(w.result.Output.Data, &data); err != nil {
			return fmt.Errorf("data %s: %w", w.result.Output.Data, err)
		}
		var got, want []string
		for _, r := range data.Results {
			if s := r.Kind + " " + r.Source; !slices.Contains(got, s) {
				got = append(got, s)
			}
		}
		for _, row := range table.Rows[1:] {
			want = append(want, row.Cells[0].Value+" "+row.Cells[1].Value)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("passages from %v, want %v", got, want)
		}
		if !w.result.Untrusted {
			return errors.New("the passages are not untrusted")
		}
		return nil
	})
	step(sc, `^the knowledge search answers "([^"]+)"$`, func(text string) error {
		w, err := world()
		if err != nil {
			return err
		}
		if w.err != nil || w.result.Output.Text != text {
			return fmt.Errorf("answer %q, error %w", w.result.Output.Text, w.err)
		}
		return nil
	})
}
