package acceptance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cucumber/godog"

	"github.com/easycraft/kleia/internal/adapters/wails"
	"github.com/easycraft/kleia/internal/modules/notes"
)

// notesView is what the interface received from the notes service (E8-7),
// as it reads it across the Wails boundary: notes, hits, or the error of
// the call.
type notesView struct {
	notes []notes.Note
	hits  []notes.Hit
	err   error
}

// initNotesView holds the steps of the notes view (E8-7); the world is the
// one of initNotes. The service is the bound one, on the store the tools
// share, and its writes notify the interface as the tools' do.
func initNotesView(sc *godog.ScenarioContext, world func() *notesWorld) {
	var view *notesView
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		view = &notesView{}
		return ctx, nil
	})
	service := func() *wails.NotesService {
		w := world()
		return wails.NewNotesService(w.store, func() { w.changes++ })
	}
	one := func(n notes.Note, err error) {
		view.notes, view.err = nil, err
		if err == nil {
			view.err = decodeInto(n, &view.notes, true)
		}
	}
	save := func(id, base string, title *string, body string) {
		one(service().Update(id, title, &body, base))
	}

	step(sc, `^the user shows the notes in the view$`, func() {
		list, err := service().List()
		view.err = err
		if err == nil {
			view.err = decodeInto(list, &view.notes, false)
		}
	})
	step(sc, `^the user searches the notes for "([^"]+)" in the view$`, func(query string) {
		hits, err := service().Search(query)
		view.err = err
		if err == nil {
			view.err = decodeInto(hits, &view.hits, false)
		}
	})
	step(sc, `^the user opens the note "([^"]+)" in the view$`, func(id string) {
		one(service().Get(id))
	})
	step(sc, `^the user creates the note "([^"]*)" in the view with the body:$`, func(title string, doc *godog.DocString) {
		one(service().Create(title, doc.Content+"\n"))
	})
	step(sc, `^the user saves the note "([^"]+)" loaded at "([^"]+)" in the view, titled "([^"]+)", with the body:$`,
		func(id, base, title string, doc *godog.DocString) {
			save(id, base, &title, doc.Content+"\n")
		})
	step(sc, `^the user saved the note "([^"]+)" loaded at "([^"]+)" in the view with the body:$`,
		func(id, base string, doc *godog.DocString) error {
			save(id, base, nil, doc.Content+"\n")
			return view.err
		})
	step(sc, `^the user (opens|saves|deletes) the unknown note "([^"]+)" in the view$`, func(action, id string) {
		switch action {
		case "opens":
			one(service().Get(id))
		case "deletes":
			view.err = service().Delete(id)
		default:
			save(id, notesClock.Format(time.RFC3339), nil, "x\n")
		}
	})
	step(sc, `^the user deletes the note "([^"]+)" in the view$`, func(id string) {
		view.err = service().Delete(id)
	})

	initNotesViewThen(sc, world, func() *notesView { return view })
}

func initNotesViewThen(sc *godog.ScenarioContext, world func() *notesWorld, view func() *notesView) {
	step(sc, `^the notes view is not refused$`, func() error { return view().err })
	step(sc, `^the notes view receives the notes "([^"]*)"$`, func(ids string) error {
		v := view()
		if v.err != nil {
			return v.err
		}
		got := make([]string, 0, len(v.notes))
		for _, n := range v.notes {
			got = append(got, n.ID)
		}
		return sameText("ids", strings.Join(got, ", "), ids)
	})
	step(sc, `^the notes view receives the hits:$`, func(table *godog.Table) error {
		v := view()
		if v.err != nil {
			return v.err
		}
		var got, want []string
		for _, h := range v.hits {
			got = append(got, h.ID+" | "+h.Title+" | "+h.Snippet)
		}
		for i, row := range table.Rows {
			if i > 0 {
				want = append(want, row.Cells[0].Value+" | "+row.Cells[1].Value+" | "+row.Cells[2].Value)
			}
		}
		return sameText("hits", strings.Join(got, "\n"), strings.Join(want, "\n"))
	})
	step(sc, `^the notes view receives the note "([^"]+)" titled "([^"]+)", updated "([^"]+)", with the body:$`,
		func(id, title, updated string, doc *godog.DocString) error {
			n, err := view().note()
			if err != nil {
				return err
			}
			if n.ID != id || n.Title != title || n.Updated.Format(time.RFC3339) != updated {
				return fmt.Errorf("note %s %q updated %s, want %s %q updated %s", n.ID, n.Title, n.Updated, id, title, updated)
			}
			return sameText("body", n.Body, doc.Content+"\n")
		})
	step(sc, `^the notes view receives a new note titled "([^"]+)", updated "([^"]+)"$`, func(title, updated string) error {
		n, err := view().note()
		if err != nil {
			return err
		}
		if n.ID == "" || n.Title != title || n.Updated.Format(time.RFC3339) != updated {
			return fmt.Errorf("note %+v, want a new note %q updated %s", n, title, updated)
		}
		return nil
	})
	step(sc, `^the notes view is refused with the error code "([^"]+)"$`, func(code string) error {
		v := view()
		if v.err == nil {
			return errors.New("the call was not refused")
		}
		var sent wails.ErrorPayload
		if err := json.Unmarshal(wails.MarshalError(v.err), &sent); err != nil {
			return err
		}
		if string(sent.Code) != code {
			return fmt.Errorf("error code %q, want %q: %w", sent.Code, code, v.err)
		}
		return nil
	})
	step(sc, `^the interface is notified of (\d+) note changes?$`, func(n int) error {
		if got := world().changes; got != n {
			return fmt.Errorf("%d change notifications, want %d", got, n)
		}
		return nil
	})
}

// note is the single note the view received.
func (v *notesView) note() (notes.Note, error) {
	if v.err != nil {
		return notes.Note{}, v.err
	}
	if len(v.notes) != 1 {
		return notes.Note{}, fmt.Errorf("%d notes received, want 1", len(v.notes))
	}
	return v.notes[0], nil
}

// decodeInto reads what the service returned as the interface does, across
// the Wails boundary (JSON); single wraps a single value in a list.
func decodeInto[T any](v any, out *[]T, single bool) error {
	if single {
		one, err := roundTrip[T](v)
		*out = []T{one}
		return err
	}
	many, err := roundTrip[[]T](v)
	*out = many
	return err
}
