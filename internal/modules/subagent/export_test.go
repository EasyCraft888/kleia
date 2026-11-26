package subagent

import "time"

// SetLifetime shortens how long a sub-agent may work, for the tests.
func SetLifetime(h *Handler, d time.Duration) { h.lifetime = d }
