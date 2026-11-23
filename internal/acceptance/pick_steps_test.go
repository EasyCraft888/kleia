package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

// Pick steps (E17-4): the composer's native file dialog, scripted, behind
// ChatService.PickFiles, and RemoveAttachment, on the world of the send
// steps.

// scriptedPicker is the native file dialog: it returns the paths the
// scenario picks; none is a cancelled dialog.
type scriptedPicker struct{ paths []string }

func (p *scriptedPicker) PickFiles(context.Context) ([]string, error) { return p.paths, nil }

// emitted records the events the interface is told.
func (w *sendWorld) emitted(name string, data any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, listen := range w.listen {
		listen(name, data)
	}
	if p, ok := data.(wails.Picking); ok && name == wails.PickingEvent {
		w.picking = append(w.picking, p)
	}
	if d, ok := data.(wails.Dropped); ok && name == wails.DroppedEvent {
		w.dropped = append(w.dropped, d)
	}
	if p, ok := data.(wails.SummaryProgress); ok && name == wails.SummaryEvent {
		w.summaries = append(w.summaries, p)
	}
}

// pick picks the named files of the user's disk in the dialog, with the
// named attachments already in the composer.
func (w *sendWorld) pick(ctx context.Context, names string, accepted ...string) error {
	if err := w.services(); err != nil {
		return err
	}
	w.picker.paths = nil
	if names != "" {
		for _, n := range strings.Split(names, ", ") {
			w.picker.paths = append(w.picker.paths, filepath.Join(w.disk, n))
		}
	}
	ids, err := w.ids(accepted...)
	if err != nil {
		return err
	}
	results, err := w.chat.PickFiles(ctx, "batch", ids)
	w.keep(results, err)
	return err
}

func (w *sendWorld) result(name string) (wails.AttachResult, error) {
	for _, r := range w.results {
		if r.Name == name {
			return r, nil
		}
	}
	return wails.AttachResult{}, fmt.Errorf("no result for %s in %+v", name, w.results)
}

func pickSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the attachment settings allow (\d+) (files|MB) per message$`, func(n int, unit string) {
		if unit == "files" {
			world().limits.MaxCount = n
			return
		}
		world().limits.MaxMessageBytes = int64(n) << 20
	})
	step(sc, `^the user picks "([^"]+)" in the native dialog(?:, with "([^"]+)" already attached)?$`, func(ctx context.Context, names, accepted string) error {
		if accepted == "" {
			return world().pick(ctx, names)
		}
		return world().pick(ctx, names, accepted)
	})
	step(sc, `^the user cancels the native dialog$`, func(ctx context.Context) error {
		return world().pick(ctx, "")
	})
	step(sc, `^the interface is told the names "([^"]+)" once the dialog closes$`, func(names string) error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.picking) != 1 || w.picking[0].Batch != "batch" || strings.Join(w.picking[0].Names, ", ") != names {
			return fmt.Errorf("told %+v, want %s", w.picking, names)
		}
		return nil
	})
	step(sc, `^the interface receives no attachment and is told no names$`, func() error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.results) != 0 || len(w.picking) != 0 {
			return fmt.Errorf("results %+v, told %+v", w.results, w.picking)
		}
		return nil
	})
	step(sc, `^the picked files end, in that order, as:$`, func(table *godog.Table) error {
		w := world()
		rows := table.Rows[1:]
		if len(w.results) != len(rows) {
			return fmt.Errorf("results %+v", w.results)
		}
		for i, row := range rows {
			r, name, want := w.results[i], row.Cells[0].Value, row.Cells[1].Value
			switch {
			case r.Name != name:
				return fmt.Errorf("result %d is %s, want %s", i, r.Name, name)
			case want == "attached" && r.Attachment == nil:
				return fmt.Errorf("%s refused: %+v", name, r.Error)
			case want != "attached" && (r.Error == nil || string(r.Error.Code) != want || r.Attachment != nil):
				return fmt.Errorf("%s: %+v, want %s", name, r, want)
			}
		}
		return nil
	})
	step(sc, `^the refusal of "([^"]+)" has the parameters:$`, func(name string, table *godog.Table) error {
		r, err := world().result(name)
		if err != nil {
			return err
		}
		if r.Error == nil {
			return errors.New(name + " is not refused")
		}
		return sameParams(r.Error.Params, table)
	})
	step(sc, `^only "([^"]+)" is stored$`, func(ctx context.Context, name string) error {
		w := world()
		blobs, err := w.blobs.List(ctx)
		if err != nil {
			return err
		}
		if len(blobs) != 1 || blobs[0].ID != w.registered[name].ID {
			return fmt.Errorf("stored %v", blobs)
		}
		return nil
	})
	step(sc, `^the user removes "([^"]+)" from the composer$`, func(ctx context.Context, name string) error {
		w := world()
		info, ok := w.registered[name]
		if !ok {
			return fmt.Errorf("%s is not registered", name)
		}
		if err := w.chat.RemoveAttachment(ctx, info.ID, name); err != nil {
			if c, ok := errcode.As(err); ok {
				return fmt.Errorf("remove: %s", c.Code)
			}
			return err
		}
		return nil
	})
}
