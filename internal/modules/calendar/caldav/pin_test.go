package caldav

import "testing"

func TestPinned(t *testing.T) {
	for _, c := range []struct {
		typed, target string
		want          bool
	}{
		{"example.com", "example.com", true},
		{"example.com", "CalDAV.Example.com.", true},
		{"example.com", "evilexample.com", false},
		{"example.com", "example.com.evil.test", false},
		{"cal.example.com", "example.com", false},
		{"127.0.0.1", "127.0.0.1", true},
		{"0.0.1", "127.0.0.1", false},
		{"", "example.com", false},
	} {
		if got := pinned(c.typed, c.target); got != c.want {
			t.Errorf("pinned(%q, %q) = %v", c.typed, c.target, got)
		}
	}
}
