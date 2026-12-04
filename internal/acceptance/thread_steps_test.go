package acceptance_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/errcode"
)

// Thread steps (E17-7): the attachments of an opened conversation, and the
// Open and Save as actions of ChatService, with the system's default
// application and the native save dialog scripted, on the world of the send
// steps.

// recordingOpener is the system's default application: it records the
// files it is asked to open, or fails.
type recordingOpener struct {
	mu     sync.Mutex
	opened []string
	fail   bool
}

func (o *recordingOpener) OpenFile(path string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail {
		return errors.New("no application for this file")
	}
	o.opened = append(o.opened, path)
	return nil
}

func (o *recordingOpener) paths() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.opened...)
}

// scriptedSaveDialog is the native save dialog: it returns the path the
// scenario chose (empty: cancelled) and records the name it proposed. Save
// as opens in the system's default folder (F1-9): it names none.
type scriptedSaveDialog struct {
	path     string
	proposed []string
}

func (d *scriptedSaveDialog) SaveFile(_ context.Context, _, name string) (string, error) {
	d.proposed = append(d.proposed, name)
	return d.path, nil
}

// attachmentAction opens or saves the target attachment through the
// interface's ChatService.
func (w *sendWorld) attachmentAction(ctx context.Context, action, id string) error {
	if err := w.services(); err != nil {
		return err
	}
	w.target = id
	if action == "opens" {
		w.actionErr = w.chat.OpenAttachment(ctx, string(sendConv), id)
	} else {
		w.actionErr = w.chat.SaveAttachment(ctx, string(sendConv), id)
	}
	return nil
}

func (w *sendWorld) openedAttachment(name string) (wails.AttachmentInfo, error) {
	for _, m := range w.opened.Messages {
		for _, a := range m.Attachments {
			if a.Name == name {
				return a, nil
			}
		}
	}
	return wails.AttachmentInfo{}, fmt.Errorf("no attachment %s in %+v", name, w.opened.Messages)
}

// within tells whether path is under dir.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func threadSteps(sc *godog.ScenarioContext, world func() *sendWorld) {
	step(sc, `^the attachment "([^"]+)" is shown as (available|no longer available)$`, func(name, state string) error {
		a, err := world().openedAttachment(name)
		if err != nil {
			return err
		}
		if a.Available != (state == "available") {
			return fmt.Errorf("%s: available %v", name, a.Available)
		}
		return nil
	})
	step(sc, `^the user (opens|saves) "([^"]+)" from the thread$`, func(ctx context.Context, action, name string) error {
		w := world()
		return w.attachmentAction(ctx, action, w.registered[name].ID)
	})
	step(sc, `^the user opened "([^"]+)" from the thread$`, func(ctx context.Context, name string) error {
		w := world()
		if err := w.attachmentAction(ctx, "opens", w.registered[name].ID); err != nil {
			return err
		}
		return w.actionErr
	})
	step(sc, `^the user (opens|saves) the attachment from the thread$`, func(ctx context.Context, action string) error {
		w := world()
		id := w.target
		if id == "" {
			id = w.registered["photo.png"].ID
		}
		return w.attachmentAction(ctx, action, id)
	})
	step(sc, `^the attachment id is unknown$`, func() {
		world().target = strings.Repeat("ab", 32)
	})
	step(sc, `^the system cannot open files$`, func() {
		world().opener.fail = true
	})
	step(sc, `^the default application opens a copy named "([^"]+)" in a temporary folder outside Kleia's folders$`, func(name string) error {
		w := world()
		if w.actionErr != nil {
			return w.actionErr
		}
		opened := w.opener.paths()
		if len(opened) != 1 {
			return fmt.Errorf("opened %v", opened)
		}
		path := opened[0]
		if filepath.Base(path) != name || !within(path, w.temp) || within(path, w.dirs.Data) {
			return fmt.Errorf("opened %s", path)
		}
		return nil
	})
	step(sc, `^the copy holds the bytes of "([^"]+)"$`, func(name string) error {
		w := world()
		data, err := os.ReadFile(w.opener.paths()[0])
		if err != nil {
			return err
		}
		if !bytes.Equal(data, w.contents[name]) {
			return errors.New("the copy differs")
		}
		return nil
	})
	step(sc, `^the copy of "([^"]+)" is gone$`, func(string) error {
		w := world()
		path := w.opener.paths()[0]
		if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s is still there (%w)", path, err)
		}
		return nil
	})
	step(sc, `^the system's temporary folder holds the copies an earlier session of Kleia left$`, func() error {
		w := world()
		w.stale = filepath.Join(w.temp, "kleia-attachments-earlier")
		if err := os.MkdirAll(filepath.Join(w.stale, strings.Repeat("ab", 32)), 0o700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(w.stale, strings.Repeat("ab", 32), "photo.png"), []byte("x"), 0o600)
	})
	step(sc, `^the copies of the earlier session are gone$`, func() error {
		if _, err := os.Stat(world().stale); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("still there (%w)", err)
		}
		return nil
	})
	step(sc, `^the system's temporary folder still holds the other files it had$`, func() error {
		_, err := os.Stat(filepath.Join(world().temp, "other-app.tmp"))
		return err
	})
	step(sc, `^another application keeps a file in the system's temporary folder$`, func() error {
		return os.WriteFile(filepath.Join(world().temp, "other-app.tmp"), nil, 0o600)
	})
	step(sc, `^the action fails with the code "([^"]+)" and the parameters:$`, func(code string, table *godog.Table) error {
		return coded(world().actionErr, code, table)
	})
	step(sc, `^the action fails with the code "([^"]+)" and the id of the attachment$`, func(code string) error {
		w := world()
		c, ok := errcode.As(w.actionErr)
		if !ok || string(c.Code) != code || c.Params["id"] != w.target || len(c.Params) != 1 {
			return fmt.Errorf("error %w, want %s with the id %s", w.actionErr, code, w.target)
		}
		return nil
	})
	step(sc, `^the action succeeds$`, func() error {
		return world().actionErr
	})
	step(sc, `^the user's disk already holds "([^"]+)", readable by its owner only$`, func(rel string) error {
		w := world()
		path := filepath.Join(w.disk, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte("old"), 0o600)
	})
	step(sc, `^"([^"]+)" on the user's disk has the mode (\d+)$`, func(rel string, mode string) error {
		if runtime.GOOS == "windows" {
			return godog.ErrSkip // no Unix modes
		}
		info, err := os.Stat(filepath.Join(world().disk, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if got := fmt.Sprintf("%o", info.Mode().Perm()); got != mode {
			return fmt.Errorf("mode %s, want %s", got, mode)
		}
		return nil
	})
	step(sc, `^the user will choose "([^"]+)" on their disk in the save dialog$`, func(rel string) error {
		w := world()
		w.saver.path = filepath.Join(w.disk, filepath.FromSlash(rel))
		return os.MkdirAll(filepath.Dir(w.saver.path), 0o700)
	})
	step(sc, `^the user will choose "([^"]+)" in Kleia's data folder in the save dialog$`, func(name string) error {
		w := world()
		w.saver.path = filepath.Join(w.dirs.Data, name)
		return nil
	})
	step(sc, `^the user will cancel the save dialog$`, func() {
		world().saver.path = ""
	})
	step(sc, `^the save dialog proposed the name "([^"]+)"$`, func(name string) error {
		w := world()
		if w.actionErr != nil {
			return w.actionErr
		}
		if fmt.Sprint(w.saver.proposed) != fmt.Sprint([]string{name}) {
			return fmt.Errorf("proposed %v", w.saver.proposed)
		}
		return nil
	})
	step(sc, `^"([^"]+)" on the user's disk holds the bytes of "([^"]+)"$`, func(rel, name string) error {
		w := world()
		data, err := os.ReadFile(filepath.Join(w.disk, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		if !bytes.Equal(data, w.contents[name]) {
			return errors.New("the saved file differs")
		}
		return nil
	})
	step(sc, `^nothing is written on the user's disk$`, func() error {
		w := world()
		entries, err := os.ReadDir(w.disk)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if _, original := w.contents[e.Name()]; !original {
				return fmt.Errorf("written: %s", e.Name())
			}
		}
		return nil
	})
	step(sc, `^Kleia's data folder holds no "([^"]+)"$`, func(name string) error {
		if _, err := os.Stat(filepath.Join(world().dirs.Data, name)); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s exists (%w)", name, err)
		}
		return nil
	})
	step(sc, `^no application is opened and no save dialog is shown$`, func() error {
		w := world()
		if len(w.opener.paths()) != 0 || len(w.saver.proposed) != 0 {
			return fmt.Errorf("opened %v, proposed %v", w.opener.paths(), w.saver.proposed)
		}
		return nil
	})
}
