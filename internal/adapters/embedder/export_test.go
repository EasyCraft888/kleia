package embedder

import "time"

// SetProbeTimeout replaces the probe's default timeout for a test and
// returns the restore.
func SetProbeTimeout(timeout time.Duration) func() {
	previous := probeTimeout
	probeTimeout = timeout
	return func() { probeTimeout = previous }
}
