package embedder

import "time"

// SetProbeTimeout replaces the probe's default timeout for a test and
// returns the restore.
func SetProbeTimeout(d time.Duration) func() {
	prev := probeTimeout
	probeTimeout = d
	return func() { probeTimeout = prev }
}
