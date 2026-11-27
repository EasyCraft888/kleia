package contacts

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// birthdayRe is a birthday as the port writes it: YYYY-MM-DD, or --MM-DD
// without a year.
var birthdayRe = regexp.MustCompile(`^(?:(\d{4})|-)-(\d\d)-(\d\d)$`)

// ParseBirthday reads a birthday of the port: its year (0 when none), its
// month and day. Anything else, or a date that does not exist, is
// ErrInvalidContact.
func ParseBirthday(s string) (year, month, day int, err error) {
	m := birthdayRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, 0, fmt.Errorf("%w: the birthday %q is not YYYY-MM-DD nor --MM-DD", ErrInvalidContact, s)
	}
	if m[1] != "" {
		year, _ = strconv.Atoi(m[1])
	}
	month, _ = strconv.Atoi(m[2])
	day, _ = strconv.Atoi(m[3])
	check := year
	if check == 0 {
		check = 2000 // a leap year: --02-29 exists
	}
	if t := time.Date(check, time.Month(month), day, 0, 0, 0, 0, time.UTC); t.Month() != time.Month(month) || t.Day() != day {
		return 0, 0, 0, fmt.Errorf("%w: the birthday %q does not exist", ErrInvalidContact, s)
	}
	return year, month, day, nil
}

// FormatBirthday writes a birthday of the port: YYYY-MM-DD, or --MM-DD when
// year is 0; empty when the month or the day is 0.
func FormatBirthday(year, month, day int) string {
	switch {
	case month <= 0 || day <= 0:
		return ""
	case year <= 0:
		return fmt.Sprintf("--%02d-%02d", month, day)
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}
