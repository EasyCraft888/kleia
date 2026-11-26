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
