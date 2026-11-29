package ports_test

import (
	"testing"

	"github.com/easycraft/kleia/internal/ports"
)

// TestLeavesMachine: only a loopback host, or a host the user trusts, keeps
// a document on this computer; anything not understood leaves it.
func TestLeavesMachine(t *testing.T) {
	cases := []struct {
		url     string
		trusted bool
		leaves  bool
	}{
		{"http://localhost:5001", false, false},
		{"http://LOCALHOST:5001", false, false},
		{"http://LocalHost./", false, false},
		{"http://localhost.:5001", false, false},
		{"http://localhost..:5001", false, true},
		{"http://127.0.0.1:5001", false, false},
		{"http://127.1.2.3/", false, false},
		{"http://[::1]:5001", false, false},
		{"http://[::1]/v1", false, false},
		{"http://[0:0:0:0:0:0:0:1]:5001", false, false},
		{"https://docling.team.example", false, true},
		{"https://docling.team.example", true, false},
		{"http://192.168.1.10:5001", false, true},
		{"http://[fe80::1]:5001", false, true},
		{"http://localhost.example.com", false, true},
		{"http://128.0.0.1", false, true},
		{"localhost:5001", false, true},
		{"", false, true},
		{"http://%zz", false, true},
		{"http://%zz", true, false},
	}
	for _, c := range cases {
		if got := ports.LeavesMachine(c.url, c.trusted); got != c.leaves {
			t.Errorf("LeavesMachine(%q, %t) = %t, want %t", c.url, c.trusted, got, c.leaves)
		}
	}
}

// TestSameHost: a key goes to the host and port it was typed for only,
// whatever the case or the scheme; nothing matches an empty host.
func TestSameHost(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://q.example:6333", "http://Q.EXAMPLE:6333/path", true},
		{"http://127.0.0.1:8765", "http://127.0.0.1:8765", true},
		{"https://q.example", "https://q.example:443", false},
		{"https://q.example", "https://evil.example", false},
		{"", "", false},
		{"not a url", "not a url", false},
		{"http://%zz", "http://%zz", false},
		{"https://q.example", "http://%zz", false},
	} {
		if got := ports.SameHost(c.a, c.b); got != c.same {
			t.Errorf("SameHost(%q, %q) = %t, want %t", c.a, c.b, got, c.same)
		}
	}
}

// TestSameEndpoint: the toolkit's address, normalised, compared by scheme,
// host and path; a change of scheme is a new endpoint.
func TestSameEndpoint(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"", ports.DefaultToolkitURL, true},
		{"", ports.DefaultToolkitURL + "/", true},
		{"https://T.example/", "HTTPS://t.example", true},
		{"https://t.example/a", "https://t.example/a/", true},
		{"https://t.example/a", "https://t.example/A", false},
		{"http://t.example", "https://t.example", false},
		{"https://t.example", "https://t.example:443", false},
		{"https://t.example", "https://u.example", false},
		{"http://%zz", "http://%zz", false},
	} {
		if got := ports.SameEndpoint(c.a, c.b); got != c.same {
			t.Errorf("SameEndpoint(%q, %q) = %t, want %t", c.a, c.b, got, c.same)
		}
	}
}
