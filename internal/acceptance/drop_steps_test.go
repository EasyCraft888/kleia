package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
)

// Drop steps (E17-5): the native file drop on the window, scripted, behind
// ChatService.AttachDropped, on the world of the send steps.

// scriptedDrops is the window's native file drop: the scenario delivers
// the drops.
type scriptedDrops struct{ listen func(wails.FileDrop) }

func (d *scriptedDrops) OnFilesDropped(listen func(wails.FileDrop)) { d.listen = listen }

// drop drops the named files of the user's disk on the drop target.
func (w *sendWorld) drop(names, target string) error {
	if err := w.services(); err != nil {
		return err
	}
	if w.drops.listen == nil {
		return errors.New("no drop listener")
	}
	var paths []string
	for _, n := range strings.Split(names, ", ") {
		paths = append(paths, filepath.Join(w.disk, n))
	}
	w.drops.listen(wails.FileDrop{Paths: paths, Target: target})
	return nil
}

// claim claims the last drop the interface was told of, with the named
// attachments already in the composer.
func (w *sendWorld) claim(ctx context.Context, accepted ...string) error {
	w.mu.Lock()
	if len(w.dropped) == 0 {
		w.mu.Unlock()
		return errors.New("the interface was told of no drop")
	}
	handle := w.dropped[len(w.dropped)-1].Drop
	w.mu.Unlock()
	ids, err := w.ids(accepted...)
	if err != nil {
		return err
	}
	results, err := w.chat.AttachDropped(ctx, handle, ids)
	w.keep(results, err)
	return err
}

func dropSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the user drops "([^"]+)" on the chat$`, func(names string) error {
		return world().drop(names, wails.DropTargetChat)
	})
	step(sc, `^the user drops "([^"]+)" on the settings screen, which marks no target$`, func(names string) error {
		return world().drop(names, "")
	})
	step(sc, `^the user drops "([^"]+)" on an element marked as another target$`, func(names string) error {
		return world().drop(names, "notes")
	})
	step(sc, `^the interface is told the names "([^"]+)" of the drop$`, func(names string) error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.dropped) != 1 || w.dropped[0].Drop == "" || strings.Join(w.dropped[0].Names, ", ") != names {
			return fmt.Errorf("told %+v, want %s", w.dropped, names)
		}
		return nil
	})
	step(sc, `^the interface is told nothing of the drop$`, func() error {
		w := world()
		w.mu.Lock()
		defer w.mu.Unlock()
		if len(w.dropped) != 0 {
			return fmt.Errorf("told %+v", w.dropped)
		}
		return nil
	})
	step(sc, `^nothing is registered before the interface claims the drop$`, func(ctx context.Context) error {
		blobs, err := world().blobs.List(ctx)
		if err != nil {
			return err
		}
		if len(blobs) != 0 {
			return fmt.Errorf("stored %v", blobs)
		}
		return nil
	})
	step(sc, `^the interface claims the drop(?:, with "([^"]+)" already attached)?$`, func(ctx context.Context, accepted string) error {
		if accepted == "" {
			return world().claim(ctx)
		}
		return world().claim(ctx, accepted)
	})
	step(sc, `^the interface claims the drop again$`, func(ctx context.Context) error {
		return world().claim(ctx)
	})
	step(sc, `^the interface receives no attachment$`, func() error {
		if r := world().results; len(r) != 0 {
			return fmt.Errorf("results %+v", r)
		}
		return nil
	})
}
