//go:build !windows

package main

import "time"

// systemZone is the zone of the Windows registry: none elsewhere, where
// /etc/localtime tells it.
func systemZone() (*time.Location, bool) { return nil, false }
