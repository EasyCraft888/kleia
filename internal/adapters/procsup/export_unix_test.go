//go:build !windows

package procsup

// Supervise exposes the supervisor loop to the tests.
var (
	Supervise            = supervise
	WithoutSupervisorEnv = withoutSupervisorVariables
)
