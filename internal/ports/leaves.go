package ports

import (
	"net"
	"net/url"
	"strings"
)

// LeavesMachine tells whether content sent to rawURL leaves this computer
// for the consent of ADR 0057: a loopback host (localhost, 127.0.0.0/8,
// ::1, in any case, with or without a trailing dot) is this computer, and
// so is any host the user marked trusted.
func LeavesMachine(rawURL string, trusted bool) bool {
	if trusted {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return true
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}
