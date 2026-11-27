// Package ics is the adapter of local iCalendar files: a calendar.Calendar
// over one .ics file, or over the *.ics files of a folder, not of its
// subfolders (ADR 0080, § CalDAV and .ics).
//
// The path is checked by fsguard, as the files module checks its own: when
// the settings save the account (Check) and on every read, each file of a
// folder included, so that a folder no longer allowed, or a link out of
// it, is calendar.ErrPathNotAllowed. The files are read again on every
// call: there is no watcher, and no webcal: subscription. The kind is
// read-only: it has no editor. An event's opaque id is its file's name,
// its UID and its RECURRENCE-ID (EncodeID, version 1). Floating times are
// read in the user's zone. Event contents are never logged.
package ics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/easycraft/kleia/internal/fsguard"
	"github.com/easycraft/kleia/internal/modules/calendar"
	"github.com/easycraft/kleia/internal/modules/calendar/ical"
)

// idVersion is the version byte of the adapter's event ids.
const idVersion = 1

// MaxFileSize bounds one .ics file read; MaxFiles the files of a folder.
const (
	MaxFileSize = 16 << 20
	MaxFiles    = 200
)

// Guard is the path guard of the current settings: their allowed folders,
// the application's protected zones.
type Guard func() (*fsguard.Guard, error)

type config struct {
	Path string `json:"path"`
}

func decodeConfig(raw json.RawMessage) (config, error) {
	var c config
	if err := json.Unmarshal(raw, &c); err != nil || strings.TrimSpace(c.Path) == "" {
		return config{}, fmt.Errorf("%w: no path", calendar.ErrInvalidAccount)
	}
	return c, nil
}

// checkPath resolves p through the guard, for reading.
func checkPath(guard Guard, p string) (string, error) {
	if guard == nil {
		return "", fmt.Errorf("ics: %w: no guard", calendar.ErrPathNotAllowed)
	}
	g, err := guard()
	if err != nil {
		return "", fmt.Errorf("ics: %w: %w", calendar.ErrPathNotAllowed, err)
	}
	resolved, err := g.Check(p, fsguard.Read)
	if err != nil {
		return "", fmt.Errorf("ics: %w: %w", calendar.ErrPathNotAllowed, err)
	}
	return resolved, nil
}

// Check is the check of an ics account at save (calendar.Deps.Check): its
// path is in an allowed folder, out of the protected zones. It reads no
// file.
func Check(guard Guard) func(context.Context, calendar.ConnectRequest) error {
	return func(_ context.Context, r calendar.ConnectRequest) error {
		c, err := decodeConfig(r.Config)
		if err != nil {
			return err
		}
		_, err = checkPath(guard, c.Path)
		return err
	}
}

// Adapter is the calendars of one ics account: one per file.
type Adapter struct {
	path  string
	guard Guard
	zone  *time.Location
}

var _ calendar.Calendar = (*Adapter)(nil)

// New is the adapter of acc; floating times are read in zone (UTC when
// nil).
func New(acc calendar.Account, guard Guard, zone *time.Location) (*Adapter, error) {
	c, err := decodeConfig(acc.Config)
	if err != nil {
		return nil, err
	}
	if zone == nil {
		zone = time.UTC
	}
	return &Adapter{path: c.Path, guard: guard, zone: zone}, nil
}

// source is one .ics file of the account: its name, the calendar's id.
type source struct {
	name, path string
}

// sources are the account's files, checked: the file, or the *.ics
// regular files of the folder, sorted by name.
func (a *Adapter) sources() ([]source, error) {
	resolved, err := checkPath(a.guard, a.path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("ics: %w: %w", calendar.ErrUnreachable, err)
	}
	if !info.IsDir() {
		return []source{{name: filepath.Base(resolved), path: resolved}}, nil
	}
	entries, err := os.ReadDir(resolved)
	if err != nil {
		return nil, fmt.Errorf("ics: %w: %w", calendar.ErrUnreachable, err)
	}
	var out []source
	for _, e := range entries {
		if !strings.EqualFold(filepath.Ext(e.Name()), ".ics") || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p, err := checkPath(a.guard, filepath.Join(resolved, e.Name()))
		if err != nil {
			continue // a link out of the allowed folders is left out
		}
		if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		out = append(out, source{name: e.Name(), path: p})
		if len(out) == MaxFiles {
			break
		}
	}
	return out, nil
}

// source is the file named name, checked again.
func (a *Adapter) source(name string) (source, error) {
	all, err := a.sources()
	if err != nil {
		return source{}, err
	}
	for _, s := range all {
		if s.name == name {
			return s, nil
		}
	}
	return source{}, calendar.ErrEventNotFound
}

// read parses one file, bounded.
func (a *Adapter) read(s source) (*ical.File, error) {
	f, err := os.Open(s.path)
	if err != nil {
		return nil, fmt.Errorf("ics: %w: %w", calendar.ErrUnreachable, err)
	}
	defer func() { _ = f.Close() }()
	file, err := ical.Parse(io.LimitReader(f, MaxFileSize), a.zone)
	if err != nil {
		return nil, fmt.Errorf("ics: %s: %w", s.name, err)
	}
	return file, nil
}

// name is a file's calendar name: its X-WR-CALNAME, else the file name
// without .ics.
func name(s source, f *ical.File) string {
	if f != nil {
		for _, c := range f.Calendars {
			if p := c.Props.Get("X-WR-CALNAME"); p != nil {
				if v, err := p.Text(); err == nil && v != "" {
					return v
				}
			}
		}
	}
	return strings.TrimSuffix(s.name, filepath.Ext(s.name))
}

// Calendars implements calendar.Calendar: one read-only calendar per
// file; the first is the default.
func (a *Adapter) Calendars(_ context.Context) ([]calendar.Info, error) {
	all, err := a.sources()
	if err != nil {
		return nil, err
	}
	out := make([]calendar.Info, 0, len(all))
	for i, s := range all {
		f, err := a.read(s)
		if err != nil && !errors.Is(err, ical.ErrInvalid) {
			return nil, err
		}
		out = append(out, calendar.Info{ID: s.name, Name: name(s, f), ReadOnly: true, Default: i == 0})
	}
	return out, nil
}

// Events implements calendar.Calendar: every file read again, expanded in
// the window. A file that is not iCalendar is left out.
func (a *Adapter) Events(ctx context.Context, q calendar.Query) ([]calendar.Event, error) {
	all, err := a.sources()
	if err != nil {
		return nil, err
	}
	var out []calendar.Event
	for _, s := range all {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("ics: %w", err)
		}
		if len(q.Calendars) > 0 && !contains(q.Calendars, s.name) {
			continue
		}
		f, err := a.read(s)
		if errors.Is(err, ical.ErrInvalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		occs, err := f.Expand(q.From, q.To)
		if err != nil {
			return nil, err //nolint:wrapcheck // never fails
		}
		for _, o := range occs {
			e, err := event(s.name, o)
			if err == nil && calendar.MatchText(e, q.Text) {
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

func event(file string, o ical.Occurrence) (calendar.Event, error) {
	e := o.Event
	rid := ""
	if !o.RecurrenceID.IsZero() {
		rid = ical.FormatRecurrenceID(o.RecurrenceID, false)
	}
	id, err := calendar.EncodeID(idVersion, file, o.UID, rid)
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's errors
	}
	e.ID, e.Calendar = id, file
	if rid != "" {
		if e.SeriesID, err = calendar.EncodeID(idVersion, file, o.UID, ""); err != nil {
			return calendar.Event{}, err //nolint:wrapcheck // the port's errors
		}
	}
	return e, nil
}

// Get implements calendar.Calendar: the file read again.
func (a *Adapter) Get(_ context.Context, id calendar.EventID) (calendar.Event, error) {
	parts, err := calendar.DecodeID(id, idVersion, 3)
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // the port's errors
	}
	rid, err := ical.ParseRecurrenceID(parts[2])
	if err != nil {
		return calendar.Event{}, calendar.ErrEventNotFound
	}
	s, err := a.source(parts[0])
	if err != nil {
		return calendar.Event{}, err
	}
	f, err := a.read(s)
	if err != nil {
		return calendar.Event{}, calendar.ErrEventNotFound
	}
	var o ical.Occurrence
	if rid.IsZero() {
		o, err = f.Series(parts[1])
	} else {
		o, err = f.Occurrence(parts[1], rid)
	}
	if err != nil {
		return calendar.Event{}, err //nolint:wrapcheck // ical.ErrNotFound wraps the port's
	}
	return event(s.name, o)
}
