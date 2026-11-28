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

// SameHost tells whether two URLs name the same host and port, compared
// case-insensitively: where a key typed for a may be sent (ADR 0084). An
// empty host, or a URL that does not parse, matches nothing.
func SameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// SameEndpoint tells whether two toolkit addresses are the same endpoint
// once normalised as ToolkitSettings.BaseURL does ("" is
// DefaultToolkitURL, no trailing slash): the same scheme and host, compared
// case-insensitively, and the same path. http then https on the same host
// is a new endpoint. A URL that does not parse matches nothing.
func SameEndpoint(a, b string) bool {
	ua, errA := url.Parse(ToolkitSettings{URL: a}.BaseURL())
	ub, errB := url.Parse(ToolkitSettings{URL: b}.BaseURL())
	return errA == nil && errB == nil && strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Host, ub.Host) && ua.Path == ub.Path
}
