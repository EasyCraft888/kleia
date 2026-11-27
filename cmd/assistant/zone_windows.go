//go:build windows

package main

import (
	"time"
	_ "time/tzdata" // Windows has no zoneinfo of its own for time.LoadLocation

	"golang.org/x/sys/windows/registry"
)

// systemZone is the zone Windows is set to (ADR 0080, § Time zones): the
// TimeZoneKeyName of the registry, a Windows name mapped to IANA.
func systemZone() (*time.Location, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\TimeZoneInformation`, registry.QUERY_VALUE)
	if err != nil {
		return nil, false
	}
	defer func() { _ = k.Close() }()
	name, _, err := k.GetStringValue("TimeZoneKeyName")
	if err != nil {
		return nil, false
	}
	return zoneOfWindowsName(name)
}
