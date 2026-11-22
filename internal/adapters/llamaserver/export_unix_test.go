//go:build !windows

package llamaserver

// Supervise exposes the supervisor loop to the tests.
var (
	Supervise            = supervise
	WithoutSupervisorEnv = withoutSupervisorEnv
)
