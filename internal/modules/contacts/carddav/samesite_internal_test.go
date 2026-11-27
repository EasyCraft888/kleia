package carddav

import "testing"

func TestSameSiteKeepsThePasswordOnTheServersSite(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"contacts.icloud.com", "p42-contacts.icloud.com", true},
		{"cloud.example.com", "CLOUD.example.com", true},
		{"127.0.0.1", "127.0.0.1", true},
		{"cloud.example.com", "dav.example.org", false},
		{"cloud.example.com", "evil.test", false},
		{"alice.github.io", "bob.github.io", false},
		{"127.0.0.1", "10.0.0.1", false},
	} {
		if got := sameSite(c.a, c.b); got != c.want {
			t.Errorf("sameSite(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
