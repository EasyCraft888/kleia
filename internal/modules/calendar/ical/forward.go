package ical

import (
	"time"

	"github.com/teambition/rrule-go"
)

// fastForward moves the DTSTART of a series' rule close to before, so that
// the expansion of a recent window does not walk every occurrence since an
// old DTSTART (maxIterations would stop it first, silently). It moves by a
// whole number of the rule's periods, in wall-clock time, so the rule gives
// the same occurrences after the new DTSTART: by days for a daily, weekly
// or sub-daily rule (a number of days the interval divides), by months for
// a monthly or yearly one when the day of DTSTART exists in every month. A
// rule with a COUNT, or a DTSTART already after before, is left as it is.
func fastForward(r *rrule.RRule, before time.Time) {
	if r == nil || r.OrigOptions.Count != 0 {
		return
	}
	start := r.OrigOptions.Dtstart
	if !start.Before(before) {
		return
	}
	interval := max(r.OrigOptions.Interval, 1)
	var moved time.Time
	switch r.OrigOptions.Freq {
	case rrule.YEARLY, rrule.MONTHLY:
		step := interval
		if r.OrigOptions.Freq == rrule.YEARLY {
			step *= 12
		}
		if start.Day() > 28 {
			return // a 29th to 31st that AddDate would move to the next month
		}
		b := before.In(start.Location())
		months := (b.Year()-start.Year())*12 + int(b.Month()-start.Month())
		n := (months/step - 1) * step
		if n <= 0 {
			return
		}
		moved = start.AddDate(0, n, 0)
	default:
		step := periodDays(r.OrigOptions.Freq, interval)
		days := int(before.Sub(start).Hours() / 24)
		n := (days/step - 1) * step
		if n <= 0 {
			return
		}
		moved = start.AddDate(0, 0, n)
	}
	if moved.Hour() != start.Hour() || moved.Minute() != start.Minute() || moved.Second() != start.Second() || !moved.Before(before) {
		return // a wall-clock time a DST change skipped: the rule is walked from its DTSTART
	}
	r.DTStart(moved)
}

// periodDays is the smallest number of days that is a whole number of the
// rule's periods: interval days or weeks, or the days after which an
// hourly, minutely or secondly rule falls on the same wall-clock times.
func periodDays(freq rrule.Frequency, interval int) int {
	switch freq {
	case rrule.WEEKLY:
		return 7 * interval
	case rrule.HOURLY:
		return interval / gcd(24, interval)
	case rrule.MINUTELY:
		return interval / gcd(24*60, interval)
	case rrule.SECONDLY:
		return interval / gcd(24*60*60, interval)
	default: // DAILY; YEARLY and MONTHLY move by months
		return interval
	}
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
