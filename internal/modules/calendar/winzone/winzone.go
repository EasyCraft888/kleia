// Package winzone maps a Windows time zone name ("W. Europe Standard
// Time") to its IANA zone ("Europe/Berlin"), by the default territory
// ("001") of the CLDR windowsZones table (ADR 0080, § Time zones). It is
// shared by the reading of the user's zone on Windows (cmd/assistant) and
// by the Microsoft Graph adapter, whose events name Windows zones. Pure
// Go, tested on every OS.
package winzone

import (
	"strings"
	"time"
)

// IANA is the IANA zone of a Windows zone name, matched without case; ok
// is false for a name the table does not hold. An IANA name is returned as
// it is, so that a caller may pass either.
func IANA(windows string) (string, bool) {
	name := strings.TrimSpace(windows)
	if z, ok := zones[strings.ToLower(name)]; ok {
		return z, true
	}
	if strings.Contains(name, "/") || name == "UTC" {
		if _, err := time.LoadLocation(name); err == nil {
			return name, true
		}
	}
	return "", false
}

// Location is the location of a Windows or IANA zone name that Go can
// load.
func Location(name string) (*time.Location, bool) {
	z, ok := IANA(name)
	if !ok {
		return nil, false
	}
	loc, err := time.LoadLocation(z)
	return loc, err == nil
}
