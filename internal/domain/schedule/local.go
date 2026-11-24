package schedule

import (
	"errors"
	"fmt"
	"time"

	"github.com/easycraft/kleia/internal/errcode"
)

// ErrTimeFormat reports a one-shot time that is not a local wall time written
// YYYY-MM-DDTHH:MM or YYYY-MM-DDTHH:MM:SS (an offset or a zone is refused).
var ErrTimeFormat = errors.New("schedule: the time is not YYYY-MM-DDTHH:MM[:SS] without an offset")

var localLayouts = []string{"2006-01-02T15:04", "2006-01-02T15:04:05"}

// ParseLocal reads a wall time with no offset in loc. A time the clocks
// skip (a daylight saving gap) is schedule.time_nonexistent; a time they
// repeat is accepted, at one of its two instants, which its offset tells.
func ParseLocal(s string, loc *time.Location) (time.Time, error) {
	for _, layout := range localLayouts {
		wall, err := time.Parse(layout, s)
		if err != nil {
			continue
		}
		t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, loc)
		if t.Year() != wall.Year() || t.YearDay() != wall.YearDay() ||
			t.Hour() != wall.Hour() || t.Minute() != wall.Minute() || t.Second() != wall.Second() {
			return time.Time{}, fmt.Errorf("schedule: %w", errcode.New(errcode.ScheduleTimeNonexistent))
		}
		return t, nil
	}
	return time.Time{}, ErrTimeFormat
}
